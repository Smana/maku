// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mdlinks"
	"github.com/Smana/maku/internal/factory/renderproof"
	"github.com/Smana/maku/internal/factory/semverdiff"
)

var updateKnownBad = flag.Bool("update-known-bad", false, "rewrite website/data/known-bad.json from testdata/knownbad")

const (
	knownBadDir  = "testdata/knownbad"
	knownBadData = "../../../website/data/known-bad.json"
	catalogFile  = "../../../charts/agent-factory/tests/golden/catalog.yaml"

	wantRefused     = "refused"
	wantGetsThrough = "gets_through"
	wantArms        = "arms" // a policy's control: a good change, so a refusal is the diff's
)

// knownBad is one change the gate should refuse, or its policy's control. A refused case is handed
// to a human for Reason, a fragment of statedReason. A gets_through case is a known gap: Link says
// where it is tracked.
type knownBad struct {
	Policy string         `json:"policy"`
	Why    string         `json:"why"`
	Want   string         `json:"want"`
	Link   string         `json:"link,omitempty"`
	Reason string         `json:"reason,omitempty"`
	Files  []knownBadFile `json:"files"`
	// Proof is what the rendered manifests show of the change. A case with one is judged with the
	// proof a live policy needs in a repository Flux delivers (allow: versions), its check green.
	Proof *knownBadProof `json:"proof,omitempty"`
}

type knownBadProof struct {
	Changes []renderproof.Change `json:"changes"`
	Unseen  []string             `json:"unseen,omitempty"`
}

// knownBadFile is one changed file; a nil side is an added or a removed file.
type knownBadFile struct {
	Path string  `json:"path"`
	Base *string `json:"base,omitempty"`
	Head *string `json:"head,omitempty"`
}

// knownBadPolicies are the mechanical policies: the catalog's as the chart renders them, then
// policies.yaml's.
func knownBadPolicies(t *testing.T) map[string]config.PolicySpec {
	t.Helper()
	out := map[string]config.PolicySpec{}
	raw, err := os.ReadFile(filepath.Join(knownBadDir, "policies.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.UnmarshalStrict(raw, &out); err != nil {
		t.Fatal(err)
	}
	if raw, err = os.ReadFile(catalogFile); err != nil {
		t.Fatal(err)
	}
	dec := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader(raw), 4096)
	for {
		var mp v1alpha1.MergePolicy
		if err := dec.Decode(&mp); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("%s: %v", catalogFile, err)
		}
		if mp.Name != "" && mp.Spec.DiffShape != "" { // prose needs a judgement: it has no case here
			out[mp.Name] = mp.Spec.PolicySpec
		}
	}
	return out
}

// decideKnownBad is the gate's decision on c's diff in a pull request that is otherwise perfect:
// every check green, the author right, the caps free. The policy is in shadow, whose conditions are
// live's: "shadow" is what it would merge. The string is the decision's statedReason.
func decideKnownBad(t *testing.T, policy string, spec config.PolicySpec, c knownBad) (ArmDecision, string) {
	t.Helper()
	if c.Proof != nil {
		spec.Proof = &config.Proof{Kind: config.ProofRendered, Check: "proof",
			Workflow: ".github/workflows/rendered-proof.yaml", Allow: config.ProofAllowVersions}
	}
	cl, refusal := config.Resolve(policy, spec, config.Binding{Name: policy, Mode: "shadow"}, config.PolicyContext{}, config.Merge{})
	if refusal != nil {
		t.Fatalf("%s does not resolve: %+v", policy, refusal)
	}
	in := gateInputs()
	in.Task = armTask(policy, "solo", "")
	in.Cfg.Repositories[0].Classes = map[string]config.Class{policy: cl}
	if cl.Adopted() {
		bot := cl.Author.Adopt.Logins[0]
		in.PR.Author, in.PR.HeadRef = bot, "renovate/app"
		in.Adoption = Adoption{Read: true, CommitAuthors: []string{bot}, Pushed: pushFactory}
		in.Checks.Statuses = append(in.Checks.Statuses, forge.Status{Context: cl.ReleaseAgeCheck, State: "SUCCESS", Creator: bot})
	}
	if c.Proof != nil {
		in.Checks.Runs = append(in.Checks.Runs, forge.Check{Name: "proof", State: "SUCCESS", Conclusion: "SUCCESS", App: forge.ActionsApp})
		in.Proof = ProofRead{Check: "proof", Path: spec.Proof.Workflow, Event: "pull_request", Branch: in.PR.HeadRef,
			Report: &renderproof.Report{Changes: c.Proof.Changes, Unseen: c.Proof.Unseen}}
	}
	in.Files.Base, in.Files.Head, in.Stats = map[string]string{}, map[string]string{}, nil
	for _, f := range c.Files {
		st := forge.FileStat{Path: f.Path, Status: "modified"}
		var base, head []string
		if f.Base != nil {
			in.Files.Base[f.Path] = *f.Base
			base = strings.SplitAfter(*f.Base, "\n")
		} else {
			st.Status = "added"
		}
		if f.Head != nil {
			in.Files.Head[f.Path] = *f.Head
			head = strings.SplitAfter(*f.Head, "\n")
		} else {
			st.Status = "removed"
		}
		for _, l := range head {
			if !slices.Contains(base, l) {
				st.Additions++
			}
		}
		for _, l := range base {
			if !slices.Contains(head, l) {
				st.Deletions++
			}
		}
		in.Stats = append(in.Stats, st)
	}
	d := DecideArm(in)
	return d, statedReason(cl, in, d)
}

// statedReason is the reason the policy gave. Every diff shape refuses as class_mismatch, and every
// report with a refused field as proof_fields, so the shape's or the proof's own words are appended,
// from the check the gate calls: without them a case could be refused for another one's cause and
// still pass.
func statedReason(cl config.Class, in ArmInputs, d ArmDecision) string {
	reason := refused(d)
	if strings.HasPrefix(reason, "proof_") {
		return reason + ": " + proofDetail(cl, in)
	}
	if reason != "class_mismatch" {
		return reason
	}
	shapes := map[string]func(base, head map[string]string) (bool, string){
		"links-only": func(base, head map[string]string) (bool, string) {
			v := mdlinks.Judge(base, head).Violation
			return v == "", v
		},
		"semver-patch": semverdiff.Patch,
		"semver-minor": semverdiff.Minor,
	}
	if shape := shapes[cl.DiffShape]; shape != nil {
		_, why := shape(in.Files.Base, in.Files.Head)
		reason += ": " + why
	}
	return reason
}

// published is a policy's line on the Public record page.
type published struct {
	Cases   int         `json:"cases"`
	Refused int         `json:"refused"`
	Through []throughIt `json:"through"`
}

type throughIt struct {
	Why  string `json:"why"`
	Link string `json:"link"`
}

// Every mechanical policy refuses the changes known to be bad for it, but for the gaps written down
// as gets_through. A case whose result changes, either way, fails here, and so does a published
// count that is not these cases'.
func TestTheGateOnKnownBadChanges(t *testing.T) {
	got := map[string]published{}
	policies := knownBadPolicies(t)
	dirs, err := os.ReadDir(knownBadDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		if _, ok := policies[d.Name()]; d.IsDir() && !ok {
			t.Errorf("%s/%s matches no policy: its cases are not run", knownBadDir, d.Name())
		}
	}
	for policy, spec := range policies {
		paths, err := filepath.Glob(filepath.Join(knownBadDir, policy, "*.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		p, control := published{Through: []throughIt{}}, false
		for _, path := range paths {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var c knownBad
			if err := yaml.UnmarshalStrict(raw, &c); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			name := policy + "/" + strings.TrimSuffix(filepath.Base(path), ".yaml")
			if c.Policy != policy || c.Why == "" || len(c.Files) == 0 || (c.Want == wantGetsThrough) != (c.Link != "") ||
				(c.Want == wantRefused) != (c.Reason != "") {
				t.Fatalf("%s: wants its directory's policy, a why, files, a link exactly when it gets through "+
					"and a reason exactly when it is refused", name)
			}
			t.Run(name, func(t *testing.T) {
				d, reason := decideKnownBad(t, policy, spec, c)
				verdict := "shadow"
				if c.Want == wantRefused {
					verdict = "human" // wait is no refusal: it may still merge
				}
				if d.Verdict != verdict || !strings.Contains(reason, c.Reason) {
					t.Fatalf("want %s %q, the gate says %s %q", c.Want, c.Reason, d.Verdict, reason)
				}
			})
			switch c.Want {
			case wantArms:
				control = true
			case wantRefused:
				p.Cases, p.Refused = p.Cases+1, p.Refused+1
			case wantGetsThrough:
				p.Cases++
				p.Through = append(p.Through, throughIt{Why: c.Why, Link: c.Link})
			default:
				t.Fatalf("%s: want %q", name, c.Want)
			}
		}
		if !control || p.Cases == 0 {
			t.Fatalf("%s has %d cases, control %v: a policy needs a good change and at least one bad one", policy, p.Cases, control)
		}
		got[policy] = p
	}
	want, err := json.MarshalIndent(map[string]any{"policies": got}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if *updateKnownBad {
		if err := os.WriteFile(knownBadData, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if have, err := os.ReadFile(knownBadData); err != nil || !bytes.Equal(have, want) {
		t.Fatalf("website/data/known-bad.json is not these cases (%v): run go test ./internal/factory/reconciler -run TestTheGateOnKnownBadChanges -update-known-bad", err)
	}
}
