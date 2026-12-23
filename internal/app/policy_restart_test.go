// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/configsource"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/factory/resources"
	"github.com/Smana/maku/internal/factory/statuswriter"
	"github.com/Smana/maku/internal/runwatch"
)

// The versions of docs-links a repository's file goes through.
const (
	fileFence   = "factory: aws-0\n"
	fileBroken  = "factory: aws-0\nmergePolicies: [{name: docs-links, mode: shadwo}]\n"
	fileNone    = "factory: aws-0\nmergePolicies: [{name: revert, mode: shadow}]\n"
	fileShadow  = "factory: aws-0\nmergePolicies: [{name: docs-links, mode: shadow, maxModifiedLines: 10}]\n"
	fileLive    = "factory: aws-0\nmergePolicies: [{name: docs-links, mode: live, maxModifiedLines: 10}]\n"
	fileTighter = "factory: aws-0\nmergePolicies: [{name: docs-links, mode: live, maxModifiedLines: 5}]\n"
	fileLooser  = "factory: aws-0\nmergePolicies: [{name: docs-links, mode: live, maxModifiedLines: 50}]\n"
)

// policyWorld is one repository's docs-links across the factory's starts: the status writer's
// passes write Repository.status, and the next start seeds its watch from what they wrote.
type policyWorld struct {
	t      *testing.T
	kube   client.Client
	drops  bool // the CRD is older than liveClass: the API server drops it
	cfg    config.Config
	hashes int
	live   *config.Live
	watch  *mergepolicy.Watch
	fence  *fence.Fence
	github func() (path string, body []byte, found bool, err error) // the next fence read's answer
	writer *statuswriter.Writer
	kicked bool
	last   string // the last valid file, as Repository.status.config names it; "" once it is gone
}

func newPolicyWorld(t *testing.T) *policyWorld {
	t.Helper()
	sch, err := factoryScheme(runwatch.DefaultKind)
	if err != nil {
		t.Fatal(err)
	}
	w := &policyWorld{t: t, cfg: config.Config{Factory: "aws-0", PolicyManagement: config.PolicyManagement{Stage: config.StageManage},
		Policies:     map[string]config.ServedPolicy{"docs-links": {Generation: 1}},
		Repositories: []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityRepository}}}}
	repo := &factoryv1.Repository{ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "ns"}, Spec: factoryv1.RepositorySpec{Repository: "O/r"}}
	w.kube = fake.NewClientBuilder().WithScheme(sch).WithObjects(repo).WithStatusSubresource(repo).WithInterceptorFuncs(interceptor.Funcs{
		SubResourceUpdate: func(ctx context.Context, c client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if r, ok := o.(*factoryv1.Repository); ok && w.drops {
				for i := range r.Status.Classes {
					r.Status.Classes[i].LiveClass = ""
				}
			}
			return c.SubResource(sub).Update(ctx, o, opts...)
		}}).Build()
	w.restart()
	return w
}

// restart is a new process: a watch seeded from the cluster, and its status writer.
func (w *policyWorld) restart() {
	w.t.Helper()
	log := slog.New(slog.DiscardHandler)
	w.live, w.kicked = config.NewLive(w.config()), false
	watch := &mergepolicy.Watch{Cfg: w.live, Metrics: quietRecorder{}, OnDemotionChange: func() { w.kicked = true }}
	w.watch = watch
	if err := seedPolicyWatch(w.t.Context(), w.kube, "ns", watch, time.Millisecond, log); err != nil {
		w.t.Fatal(err)
	}
	w.live.Prepare(func(c *config.Config) { c.SetClassSource(watch.Classes) })
	w.fence = &fence.Fence{Name: "aws-0", Repositories: func() []string { return []string{"o/r"} }, Stale: time.Hour, Now: time.Now,
		Read: func(context.Context, string) (string, []byte, bool, error) { return w.github() }}
	followFile(w.fence, watch)
	if w.last != "" {
		w.fence.SeedLastValid("o/r")
		watch.SeedValid(w.t.Context(), "o/r", []byte(w.last))
	}
	inputs := factoryStatusInputs("ns", &configsource.Source{Live: w.live}, w.kube,
		&repoConns{}, func() *mergepolicy.Watch { return watch }, &decision.Recorder{}, nil, nil, nil, log)
	w.writer = &statuswriter.Writer{Client: w.kube, Namespace: "ns", Inputs: func(ctx context.Context) statuswriter.Inputs {
		in := inputs(ctx)
		in.Outcomes = w.outcomes()
		return in
	}}
}

// outcomes are what a Source says of the Repository: its own bindings, under central authority.
func (w *policyWorld) outcomes() []configsource.Outcome {
	o := configsource.Outcome{Kind: resources.KindRepository, Name: "r", Repository: "O/r", ObservedGeneration: 1}
	for _, rc := range w.live.Current().Repositories {
		o.Accepted, o.ServedGeneration = true, 1
		if cl, ok := rc.Classes["docs-links"]; ok {
			mode := config.ModeShadow
			if cl.Live {
				mode = config.ModeLive
			}
			o.Bindings = append(o.Bindings, resources.BindingOutcome{Repository: "r", Name: "docs-links", Mode: mode, PolicyGeneration: 1, Accepted: true, Served: true})
		}
	}
	return []configsource.Outcome{o}
}

func (w *policyWorld) config() *config.Config {
	w.hashes++
	c := w.cfg
	c.Hash = fmt.Sprint(w.hashes)
	return &c
}

// pass is a status pass.
func (w *policyWorld) pass() {
	w.t.Helper()
	w.kicked = false
	if err := w.writer.WriteOnce(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

// read is a fence read of the repository's file, and the pass it kicks, if it kicks one.
func (w *policyWorld) read(file string) { w.readAt(repopath.File, file) }

// readAt is read of the file under the name path.
func (w *policyWorld) readAt(path, file string) {
	w.t.Helper()
	w.answer(path, []byte(file), true, nil)
	if file != fileBroken && file != "" {
		w.last = file
	}
}

// deleted is a fence read that finds the file under neither name.
func (w *policyWorld) deleted() {
	w.t.Helper()
	w.answer(repopath.File, nil, false, nil)
	w.last = ""
}

// failed are fence reads that say nothing of the file: GitHub fails, gives an empty body, or holds
// the file under both names.
func (w *policyWorld) failed() {
	w.t.Helper()
	w.answer("", nil, false, errors.New("github: 503"))
	w.read("")
	w.answer(repopath.File, nil, false, repopath.Both(repopath.File))
	w.answer("", nil, false, context.DeadlineExceeded)
}

// answer is a fence read GitHub answers so, and the pass it kicks, if it kicks one.
func (w *policyWorld) answer(path string, body []byte, found bool, err error) {
	w.t.Helper()
	w.github = func() (string, []byte, bool, error) { return path, body, found, err }
	if got := w.fence.Refresh(w.t.Context()); (got != nil) != (err != nil && !errors.Is(err, repopath.ErrBoth)) {
		w.t.Fatalf("fence: %v, GitHub said %v", got, err)
	}
	if w.kicked {
		w.pass()
	}
}

// publish is a config the platform changed.
func (w *policyWorld) publish(edit func(*config.Config)) {
	edit(&w.cfg)
	w.live.Publish(w.config())
}

// central serves the repository from the platform's own binding: file's docs-links, none for "".
func (w *policyWorld) central(file string) {
	w.t.Helper()
	w.publish(func(c *config.Config) {
		classes := map[string]config.Class{}
		if file != "" {
			classes["docs-links"] = w.resolve(file).Class
		}
		c.Repositories = []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityCentral, Classes: classes}}
	})
}

// own serves the repository from its own file.
func (w *policyWorld) own() {
	w.publish(func(c *config.Config) {
		c.Repositories = []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityRepository}}
	})
}

// unserved is the Repository object refused: the factory serves nothing for it.
func (w *policyWorld) unserved() {
	w.publish(func(c *config.Config) { c.Repositories = nil })
}

// policy serves the MergePolicy docs-links as spec; nil deletes it.
func (w *policyWorld) policy(spec *config.MergeClass) {
	w.publish(func(c *config.Config) {
		c.Policies = map[string]config.ServedPolicy{}
		if spec != nil {
			c.Policies["docs-links"] = config.ServedPolicy{Spec: config.PolicySpec{MergeClass: *spec}, Generation: 1}
		}
	})
}

// resolve is file's docs-links under the current config.
func (w *policyWorld) resolve(file string) mergepolicy.Resolved {
	w.t.Helper()
	c := w.cfg
	c.Repositories = []config.Repository{{Name: "o/r", ClassAuthority: config.ClassAuthorityRepository}}
	probe := &mergepolicy.Watch{Cfg: &c, Metrics: quietRecorder{}}
	probe.Observe(w.t.Context(), "o/r", []byte(file))
	s, _ := probe.Snapshot("o/r")
	r, ok := s.Classes["docs-links"]
	if !ok {
		w.t.Fatalf("setup: %+v", s)
	}
	return r
}

// promoted records on the status that a promotion took file's docs-links live, as a release before
// liveClass left it.
func (w *policyWorld) promoted(file string) {
	w.t.Helper()
	r := w.stored()
	r.Status.Promotions = []factoryv1.PromotionIntent{{Class: "docs-links", State: factoryv1.PromotionRecognized, Want: mergepolicy.Digest(w.resolve(file))}}
	if err := w.kube.Status().Update(w.t.Context(), r); err != nil {
		w.t.Fatal(err)
	}
	w.last = file
	w.restart()
}

func (w *policyWorld) stored() *factoryv1.Repository {
	w.t.Helper()
	r := &factoryv1.Repository{}
	if err := w.kube.Get(w.t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, r); err != nil {
		w.t.Fatal(err)
	}
	return r
}

// servedLive is whether the gate decides on docs-links as live.
func (w *policyWorld) servedLive() bool {
	s, err := w.watch.Authority("o/r")
	return err == nil && s.Classes["docs-links"].Class.Live
}

// large is a policy whose class is over what the status keeps of one.
func large() *config.MergeClass {
	c := &config.MergeClass{}
	for i := range 60 {
		c.AllowedFiles = append(c.AllowedFiles, fmt.Sprintf("^docs/%d/%s$", i, strings.Repeat("a", 400)))
	}
	return c
}

// EP7 across starts: a policy of a repository's own file is served live over a version that was
// proven, or a tightening of it, and over nothing else. The first group drops a proof for good; in
// the second nothing the repository or the platform decided took it away, so no start may lose it.
func TestAProofAcrossStarts(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(*policyWorld)
		live bool
	}{
		// Live without proof.
		"the section removed, then added back by hand": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileFence)
			w.read(fileLive)
		}, false},
		"the section removed before the first read, then added back": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileFence)
			w.read(fileLive)
		}, false},
		"the section removed, then added back during a restart": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileFence)
			w.restart()
			w.read(fileLive)
		}, false},
		"the binding removed, then added back during a restart": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileNone)
			w.restart()
			w.read(fileLive)
		}, false},
		"the file deleted, then added back by hand": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.deleted()
			w.read(fileLive)
		}, false},
		"the file deleted before the first read, then added back": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.deleted()
			w.read(fileLive)
		}, false},
		"the file deleted, then added back during a restart": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.deleted()
			w.restart()
			w.read(fileLive)
		}, false},
		"the file deleted, then the reads fail across a restart, then added back": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.deleted()
			w.restart()
			w.failed()
			w.pass()
			w.restart()
			w.read(fileLive)
		}, false},
		"the file deleted while demoted, then restored": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileLooser)
			w.deleted()
			w.read(fileLive)
		}, false},
		"the platform sets shadow while the file is gone, then hands over": {func(w *policyWorld) {
			w.central(fileLive)
			w.read(fileLive)
			w.central(fileShadow)
			w.deleted()
			w.own()
			w.read(fileLive)
		}, false},
		"shadow, then raised during a restart": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileShadow)
			w.restart()
			w.read(fileLive)
		}, false},
		"shadow, then raised while its MergePolicy is gone, across a restart": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileShadow)
			w.policy(nil)
			w.read(fileLive)
			w.pass()
			w.restart()
			w.policy(&config.MergeClass{})
			w.read(fileLive)
		}, false},
		"shadow, then raised after a start that did not serve the repository": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileShadow)
			w.unserved()
			w.restart()
			w.pass()
			w.own()
			w.restart()
			w.read(fileLive)
		}, false},
		"the platform sets shadow while the file declares nothing, then hands over": {func(w *policyWorld) {
			w.central(fileLive)
			w.read(fileLive)
			w.central(fileShadow)
			w.read(fileFence)
			w.own()
			w.read(fileLive)
		}, false},
		"the platform sets shadow while the file is invalid, then hands over": {func(w *policyWorld) {
			w.central(fileLive)
			w.read(fileLive)
			w.central(fileShadow)
			w.read(fileBroken)
			w.own()
			w.read(fileLive)
		}, false},
		"the platform sets shadow, then hands over during a restart": {func(w *policyWorld) {
			w.central(fileLive)
			w.read(fileLive)
			w.pass()
			w.central(fileShadow)
			w.restart()
			w.pass() // before the first read
			w.own()
			w.restart()
			w.read(fileLive)
		}, false},
		"promoted once, then the platform serves none and hands over": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.central("")
			w.read(fileFence)
			w.pass()
			w.own()
			w.restart()
			w.read(fileLive)
		}, false},
		"tightened, then restored right after a restart": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileTighter)
			w.restart()
			w.read(fileLive)
		}, false},
		"relaxed during a start that did not serve the repository": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.unserved()
			w.restart()
			w.pass()
			w.own()
			w.restart()
			w.read(fileLooser)
		}, false},
		"its MergePolicy deleted and created again looser": {func(w *policyWorld) {
			w.policy(&config.MergeClass{MaxPatchFiles: 1})
			w.promoted(fileLive)
			w.read(fileLive)
			w.policy(nil)
			w.read(fileLive)
			w.policy(&config.MergeClass{MaxPatchFiles: 9})
			w.read(fileLive)
		}, false},

		// Nothing took the proof away.
		"served live, restarted twice": {func(w *policyWorld) {
			w.promoted(fileLive)
			for range 3 {
				w.read(fileLive)
				w.pass()
				w.restart()
			}
			w.read(fileLive)
		}, true},
		"reads that fail between two good ones": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileTighter)
			w.failed()
			w.read(fileTighter)
		}, true},
		"reads that fail between two good ones, across restarts": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileTighter)
			for range 2 {
				w.failed()
				w.pass()
				w.restart()
			}
			w.failed()
			w.read(fileTighter)
		}, true},
		"the file moved to its other name": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.readAt(repopath.OldFile, fileLive)
			w.readAt(repopath.OldFile, fileTighter)
			w.read(fileTighter)
		}, true},
		"the platform's live binding, the file gone, then handed over": {func(w *policyWorld) {
			w.central(fileLive)
			w.deleted()
			w.pass()
			w.own()
			w.restart()
			w.read(fileLive)
		}, true},
		"a CRD that drops liveClass": {func(w *policyWorld) {
			w.drops = true
			w.promoted(fileLive)
			for range 2 {
				w.read(fileLive)
				w.pass()
				w.restart()
			}
			w.read(fileLive)
		}, true},
		"a class too long for the status": {func(w *policyWorld) {
			w.policy(large())
			if s := mergepolicy.ClassJSON(w.resolve(fileLive).Class); s != "" {
				w.t.Fatalf("setup: a class of %d bytes fits", len(s))
			}
			w.promoted(fileLive)
			for range 2 {
				w.read(fileLive)
				w.pass()
				w.restart()
			}
			w.read(fileLive)
		}, true},
		"upgraded while the file is invalid, then restarted": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileBroken)
			w.pass()
			w.restart()
			w.pass() // before any read
			w.read(fileBroken)
			w.pass()
			w.restart()
			w.read(fileLive)
		}, true},
		"not served for one start": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileTighter)
			w.pass()
			w.unserved()
			w.restart()
			w.pass()
			w.own()
			w.restart()
			w.read(fileTighter)
		}, true},
		"the file invalid for two starts": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileTighter)
			for range 2 {
				w.read(fileBroken)
				w.pass()
				w.restart()
			}
			w.read(fileTighter)
		}, true},
		"demoted, not served for one start, then restored": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileLooser)
			w.unserved()
			w.restart()
			w.pass()
			w.own()
			w.restart()
			w.read(fileTighter)
		}, true},
		"its MergePolicy deleted and created again": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.policy(nil)
			w.read(fileLive)
			if w.servedLive() {
				w.t.Fatal("live with no MergePolicy")
			}
			w.policy(&config.MergeClass{})
			w.read(fileLive)
		}, true},
		"its MergePolicy deleted and created again, across restarts": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.read(fileLive)
			w.read(fileTighter)
			w.policy(nil)
			for range 2 {
				w.read(fileTighter)
				w.pass()
				w.restart()
			}
			w.policy(&config.MergeClass{})
			w.read(fileTighter)
		}, true},
		"upgraded while its MergePolicy is gone, then restarted": {func(w *policyWorld) {
			w.promoted(fileLive)
			w.policy(nil)
			w.read(fileLive)
			w.pass()
			w.restart()
			w.policy(&config.MergeClass{})
			w.read(fileLive)
		}, true},
		"the platform's live binding, handed over during a restart": {func(w *policyWorld) {
			w.central(fileLive)
			w.read(fileFence)
			w.pass()
			w.own()
			w.restart()
			w.read(fileLive)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPolicyWorld(t)
			tc.run(w)
			if got := w.servedLive(); got != tc.live {
				t.Fatalf("live %v, want %v; demotions %+v, status %+v", got, tc.live, w.watch.Demotions("o/r"), w.stored().Status.Classes)
			}
		})
	}
}

// A start whose Repository list fails tries again, then fails: an empty seed would run every live
// policy of a repository's own file in shadow, and the next status pass would erase their proofs.
func TestAStartNeverSeedsFromAFailedList(t *testing.T) {
	for name, tc := range map[string]struct {
		fails int   // the lists that fail first
		err   error // how
		live  bool  // else the start fails
		lists int
	}{
		"twice, then read":          {2, errors.New("connection refused"), true, 3},
		"always":                    {99, errors.New("connection refused"), false, seedTries},
		"no right to list them":     {99, apierrors.NewForbidden(factoryv1.GroupVersion.WithResource("repositories").GroupResource(), "", errors.New("rbac")), false, seedTries},
		"an API server without it":  {99, &apimeta.NoKindMatchError{}, false, 1},
		"a start stopped meanwhile": {99, context.Canceled, false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPolicyWorld(t)
			w.promoted(fileLive)
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			lists := 0
			reader := interceptor.NewClient(w.kube.(client.WithWatch), interceptor.Funcs{
				List: func(ctx context.Context, c client.WithWatch, l client.ObjectList, opts ...client.ListOption) error {
					lists++
					if errors.Is(tc.err, context.Canceled) {
						cancel(tc.err)
					}
					if lists <= tc.fails {
						return tc.err
					}
					return c.List(ctx, l, opts...)
				}})
			watch := &mergepolicy.Watch{Cfg: w.live, Metrics: quietRecorder{}}
			err := seedPolicyWatch(ctx, reader, "ns", watch, time.Millisecond, slog.New(slog.DiscardHandler))
			if noKind := apimeta.IsNoMatchError(tc.err); (err == nil) != (tc.live || noKind) || lists != tc.lists {
				t.Fatalf("%v after %d lists, want %d", err, lists, tc.lists)
			}
			if err != nil {
				if lists == seedTries && !strings.Contains(err.Error(), "list repositories in the API group maku.ogenki.io") {
					t.Fatalf("the exit does not name the right it needs: %v", err)
				}
				return
			}
			watch.Observe(t.Context(), "o/r", []byte(fileLive))
			if s, err := watch.Authority("o/r"); err != nil || s.Classes["docs-links"].Class.Live != tc.live {
				t.Fatalf("%v %+v, want live %v", err, s.Classes["docs-links"], tc.live)
			}
		})
	}
}
