// SPDX-License-Identifier: Apache-2.0

// Package statuswriter computes what each factory resource's status should say, from what the
// factory knows. It is the contract of the status the three kinds carry:
//
//   - Desired is pure: no I/O, no clock, no cluster. The caller passes the objects, the inputs
//     and now. The writer, not Desired, preserves a condition's stored lastTransitionTime when its
//     status did not change (apimeta.SetStatusCondition semantics).
//   - Every status carries one observedGeneration, at its level and on each condition: the
//     generation the Source observed when it has an outcome for the object, the object's own
//     otherwise. Conditions: Accepted (all kinds), Connected, RepositoryFileValid and InSync
//     (Repository), BindingsValid (Repository), PrivateCode (Repository, v4 D3), Ready (Factory),
//     and Deprecated (all kinds, MR13) only while the object sets a field the next release refuses.
//   - A refused object's other conditions are still computed when its repository is served, from
//     the last good version the factory serves.
//   - A nil Inputs.Snapshot means policyManagement.read is off: RepositoryFileValid and InSync are
//     then Unknown with reason PolicyReadOff.
//   - A class's last decision is best-effort and in memory: empty after a restart or a leader
//     change until the next decision.
//   - A Repository's classes[] is also what the next start serves a repository's own file live over
//     (EP7): a pass projects what the policy watch settled, and never erases what it has not. Until
//     the watch settled the repository, and while the factory does not serve it, the stored rows stay.
//   - No counts and no spend.
package statuswriter

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/configsource"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/resources"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// Condition types besides Accepted, and the freshness a sync must have for the Factory to be Ready.
const (
	ConditionConnected           = "Connected"
	ConditionRepositoryFileValid = "RepositoryFileValid"
	ConditionInSync              = "InSync"
	ConditionReady               = "Ready"
	ConditionPaused              = "Paused"
	ConditionDeprecated          = "Deprecated"

	// ReasonPending is Accepted's reason before the factory looked at the object.
	ReasonPending = "Pending"

	syncFreshness      = 15 * time.Minute
	maxDivergences     = 5
	maxLastDecisionLen = 63
	maxBindingMessage  = 1024
	maxConsumers       = 64    // MergePolicyStatus.consumers MaxItems (B10)
	maxClasses         = 32    // RepositoryStatus.classes MaxItems
	maxVersions        = 10    // BindingStatus.versions MaxItems
	maxVersionBytes    = 16384 // and their classes together: a status is one object in etcd
)

// Inputs are what the factory knows besides the objects themselves.
type Inputs struct {
	Outcomes []configsource.Outcome
	// Synced is the last Sync: a stale or failing source makes the Factory not Ready (SyncFailing).
	Synced configsource.Synced
	// WireErr is the repository's last wiring error, nil when wired.
	WireErr func(repository string) error
	// Config is the published config.
	Config *config.Config
	// Connected is the repository's GitHub connection: True healthy, False unhealthy with a
	// message, Unknown when no call has been made yet (NotChecked).
	Connected func(repository string) (metav1.ConditionStatus, string)
	// Snapshot is the repository's file as last read; nil when policyManagement.read is off.
	Snapshot func(repository string) (mergepolicy.Snapshot, bool)
	// Demoted is the cut-over repository's live classes currently demoted to shadow by a
	// relaxation (D10), keyed by class name; nil when policyManagement.read is off.
	Demoted func(repository string) map[string]mergepolicy.Demotion
	// LastLive is the repository's classes as last served live (mergepolicy.Watch.LastLive), a
	// demoted one's included; nil when policyManagement.read is off.
	LastLive func(repository string) map[string]config.Class
	// Settled is the last read that settled what the repository's policies are proved by
	// (mergepolicy.Watch.Settled), false before this process made one; nil when
	// policyManagement.read is off.
	Settled func(repository string) (mergepolicy.Snapshot, bool)
	// Decisions is the latest decision per class of the repository.
	Decisions func(repository string) map[string]decision.Last
	Stopped   bool
	// GitHubUp is true when no served repository's checked connection is unhealthy.
	GitHubUp bool
	// Visibility is the repository's visibility as the last fence pass read it (v4 D3): public,
	// private, internal, VisibilityUnknown after a failed read, "" before the first. nil reads
	// none: PrivateCode is then NotChecked.
	Visibility func(repository string) string
	// RoutineStates holds persisted operational & breaker state keyed by lowercased repository then routine.
	RoutineStates map[string]map[string]upkeep.RoutineState
	// Tasks holds the namespace's Task objects for routine status projection.
	Tasks []v1alpha1.Task
	// ConfigLastValid returns a repository's persisted last valid default-branch file entries (D6).
	ConfigLastValid func(repository string) []repofiles.LastValid
	// ConfigInvalid returns a repository's currently invalid default-branch factory files (D6).
	ConfigInvalid func(repository string) []repofiles.InvalidEntry
}

// VisibilityUnknown is a visibility read that failed: it counts as private (D3 fails closed).
const VisibilityUnknown = "unknown"

// Status is the desired status of every object passed to Desired, by object name.
type Status struct {
	Factories     map[string]v1alpha1.FactoryStatus
	Repositories  map[string]v1alpha1.RepositoryStatus
	MergePolicies map[string]v1alpha1.MergePolicyStatus
	Routines      map[string]v1alpha1.RoutineStatus
}

// Desired returns the status each object should have, conditions stamped with now.
func Desired(in Inputs, factories []v1alpha1.Factory, repos []v1alpha1.Repository, policies []v1alpha1.MergePolicy, routines []v1alpha1.Routine, now metav1.Time) Status {
	d := desirer{
		in:           in,
		now:          now,
		served:       map[string]config.Repository{},
		repoNames:    map[string]string{},
		routineTasks: map[string][]*v1alpha1.Task{},
	}
	if in.Config != nil {
		for _, r := range in.Config.Repos() {
			d.served[strings.ToLower(r.Name)] = r
		}
	}
	for i := range in.Outcomes {
		if o := &in.Outcomes[i]; o.Kind == resources.KindRepository && o.Repository != "" {
			d.repoNames[o.Name] = strings.ToLower(o.Repository)
		}
	}
	for i := range repos {
		if repos[i].Spec.Repository != "" {
			d.repoNames[repos[i].Name] = strings.ToLower(repos[i].Spec.Repository)
		}
	}
	for i := range in.Tasks {
		t := &in.Tasks[i]
		if t.Spec.Source.Kind != v1alpha1.SourceKindRoutine {
			continue
		}
		rtName := t.Spec.Source.Ref
		if t.Spec.Routine != nil && t.Spec.Routine.Name != "" {
			rtName = t.Spec.Routine.Name
		}
		if rtName == "" {
			continue
		}
		key := strings.ToLower(t.Spec.Repository) + "\x00" + rtName
		d.routineTasks[key] = append(d.routineTasks[key], t)
	}
	out := Status{
		Factories:     map[string]v1alpha1.FactoryStatus{},
		Repositories:  map[string]v1alpha1.RepositoryStatus{},
		MergePolicies: map[string]v1alpha1.MergePolicyStatus{},
		Routines:      map[string]v1alpha1.RoutineStatus{},
	}
	for i := range factories {
		out.Factories[factories[i].Name] = d.factory(&factories[i])
	}
	for i := range repos {
		out.Repositories[repos[i].Name] = d.repository(&repos[i])
	}
	for i := range policies {
		out.MergePolicies[policies[i].Name] = d.mergePolicy(&policies[i])
	}
	for i := range routines {
		out.Routines[routines[i].Name] = d.routine(&routines[i])
	}
	return out
}

type desirer struct {
	in           Inputs
	now          metav1.Time
	served       map[string]config.Repository // lowercased owner/name
	repoNames    map[string]string            // Repository CR name -> lowercased owner/name
	routineTasks map[string][]*v1alpha1.Task  // lowercased owner/name + "\x00" + routine -> tasks
}

// observed is the generation the Source observed when it has an outcome, the object's otherwise:
// the status never claims an observation the Source did not make.
func observed(o *configsource.Outcome, objectGen int64) int64 {
	if o != nil {
		return o.ObservedGeneration
	}
	return objectGen
}

func (d *desirer) set(cs *[]metav1.Condition, gen int64, typ string, status metav1.ConditionStatus, reason, message string) {
	apimeta.SetStatusCondition(cs, metav1.Condition{Type: typ, Status: status, Reason: reason, Message: message,
		ObservedGeneration: gen, LastTransitionTime: d.now})
}

func (d *desirer) outcome(kind resources.Kind, name string) *configsource.Outcome {
	for i := range d.in.Outcomes {
		if o := &d.in.Outcomes[i]; o.Kind == kind && o.Name == name {
			return o
		}
	}
	return nil
}

func (d *desirer) accepted(cs *[]metav1.Condition, gen int64, o *configsource.Outcome) {
	switch {
	case o == nil:
		d.set(cs, gen, v1alpha1.ConditionAccepted, metav1.ConditionUnknown, ReasonPending, "the factory has not looked at this object yet")
	case o.Accepted:
		d.set(cs, gen, v1alpha1.ConditionAccepted, metav1.ConditionTrue, "Served", "")
	case o.ServedGeneration > 0:
		d.set(cs, gen, v1alpha1.ConditionAccepted, metav1.ConditionFalse, o.Reason, fmt.Sprintf("%s; serving generation %d", o.Message, o.ServedGeneration))
	default:
		d.set(cs, gen, v1alpha1.ConditionAccepted, metav1.ConditionFalse, o.Reason, o.Message)
	}
}

func (d *desirer) factory(f *v1alpha1.Factory) v1alpha1.FactoryStatus {
	o := d.outcome(resources.KindFactory, f.Name)
	g := observed(o, f.Generation)
	st := v1alpha1.FactoryStatus{ObservedGeneration: g, Stopped: d.in.Stopped}
	if d.in.Config != nil {
		st.Repositories = len(d.in.Config.Repos())
	}
	d.accepted(&st.Conditions, g, o)
	ready := func(status metav1.ConditionStatus, reason, msg string) {
		d.set(&st.Conditions, g, ConditionReady, status, reason, msg)
	}
	sync := d.in.Synced
	switch {
	case o == nil || (!o.Accepted && o.ServedGeneration == 0):
		ready(metav1.ConditionFalse, "NotAccepted", "the Factory is not accepted")
	case !d.in.GitHubUp:
		ready(metav1.ConditionFalse, "GitHubDown", "a served repository's GitHub connection is unhealthy")
	case sync.Err != nil:
		ready(metav1.ConditionFalse, "SyncFailing", sync.Err.Error())
	case sync.At.IsZero():
		ready(metav1.ConditionFalse, "SyncFailing", "no sync yet")
	case d.now.Sub(sync.At) > syncFreshness:
		ready(metav1.ConditionFalse, "SyncFailing", "no sync since "+sync.At.UTC().Format(time.RFC3339))
	case !o.Accepted:
		// The last accepted generation keeps serving (D5): the factory is up, and Accepted says why
		// the edit is not (#448).
		ready(metav1.ConditionTrue, "ServingLastGood", fmt.Sprintf("serving generation %d; generation %d refused", o.ServedGeneration, o.ObservedGeneration))
	default:
		ready(metav1.ConditionTrue, "Ready", "")
	}
	return st
}

func (d *desirer) repository(r *v1alpha1.Repository) v1alpha1.RepositoryStatus {
	o := d.outcome(resources.KindRepository, r.Name)
	g := observed(o, r.Generation)
	// RP11: the promotion paths own promotions; the status pass carries them over.
	st := v1alpha1.RepositoryStatus{ObservedGeneration: g, Promotions: r.Status.DeepCopy().Promotions}
	d.accepted(&st.Conditions, g, o)
	d.repositoryReady(&st.Conditions, g, o)
	name := r.Spec.Repository
	_, served := d.served[strings.ToLower(name)]
	switch {
	case served && d.in.Connected == nil:
		d.set(&st.Conditions, g, ConditionConnected, metav1.ConditionUnknown, "NotChecked", "")
	case served:
		switch status, msg := d.in.Connected(name); status {
		case metav1.ConditionTrue:
			d.set(&st.Conditions, g, ConditionConnected, metav1.ConditionTrue, "Healthy", "")
		case metav1.ConditionFalse:
			d.set(&st.Conditions, g, ConditionConnected, metav1.ConditionFalse, "Unhealthy", msg)
		default:
			d.set(&st.Conditions, g, ConditionConnected, metav1.ConditionUnknown, "NotChecked", "")
		}
	default:
		var err error
		if d.in.WireErr != nil {
			err = d.in.WireErr(name)
		}
		if err != nil {
			d.set(&st.Conditions, g, ConditionConnected, metav1.ConditionFalse, "WiringFailed", err.Error())
		} else {
			d.set(&st.Conditions, g, ConditionConnected, metav1.ConditionFalse, "NotServed", "")
		}
	}
	if rc, ok := d.served[strings.ToLower(name)]; ok {
		d.servedRepository(&st, r, &rc, o, g)
		d.privateCode(&st.Conditions, g, &rc)
		d.configStatus(&st, g, rc.Name)
	} else {
		st.Classes = keptRows(r.Status.Classes, nil)
		d.fileConditions(&st.Conditions, g, "", false)
		d.set(&st.Conditions, g, v1alpha1.ConditionPrivateCode, metav1.ConditionUnknown, "NotServed", "")
		d.set(&st.Conditions, g, v1alpha1.ConditionConfigValid, metav1.ConditionUnknown, "NotServed", "")
	}
	return st
}

// repositoryReady is false on a refused generation or binding, even when a last good class serves.
func (d *desirer) repositoryReady(cs *[]metav1.Condition, gen int64, o *configsource.Outcome) {
	if o == nil {
		d.set(cs, gen, ConditionReady, metav1.ConditionUnknown, ReasonPending, "the factory has not looked at this Repository yet")
		return
	}
	if !o.Accepted {
		d.set(cs, gen, ConditionReady, metav1.ConditionFalse, o.Reason, o.Message)
		return
	}
	for _, b := range o.Bindings {
		if !b.Accepted {
			d.set(cs, gen, ConditionReady, metav1.ConditionFalse, "BindingsRefused", b.Name+": "+b.Message)
			return
		}
	}
	for _, rb := range o.RoutineBindings {
		if !rb.Accepted {
			d.set(cs, gen, ConditionReady, metav1.ConditionFalse, "RoutinesRefused", rb.Name+": "+rb.Message)
			return
		}
	}
	d.set(cs, gen, ConditionReady, metav1.ConditionTrue, "Ready", "")
}

// servedRepository fills what a served repository's status says (B10, plan PR14): its classes,
// each binding's outcome, BindingsValid, routines, RoutinesValid, the counts, authority, file
// conditions and resolved merge.
func (d *desirer) servedRepository(st *v1alpha1.RepositoryStatus, r *v1alpha1.Repository, rc *config.Repository, o *configsource.Outcome, g int64) {
	st.Authority = config.ClassAuthorityCentral
	if d.in.Config.RepositoryAuthoritative(rc) {
		st.Authority = config.ClassAuthorityRepository
	}
	m := *rc.Merge.DeepCopy()
	st.Merge, st.MergeDefaulted = &m, slices.Clone(rc.MergeDefaulted)
	if rc.Merge.Paused != nil {
		d.set(&st.Conditions, g, ConditionPaused, metav1.ConditionTrue, "OperatorPaused", rc.Merge.Paused.Reason)
	} else {
		d.set(&st.Conditions, g, ConditionPaused, metav1.ConditionFalse, "NotPaused", "")
	}
	var last map[string]decision.Last
	if d.in.Decisions != nil {
		last = d.in.Decisions(rc.Name)
	}
	stamp := func(b *v1alpha1.BindingStatus) {
		if l, ok := last[b.Name]; ok {
			b.LastDecision = truncate(l.Verdict+":"+l.Reason, maxLastDecisionLen)
			at := metav1.NewTime(l.At.Truncate(time.Second)) // the API server stores seconds
			b.LastDecisionAt = &at
		}
	}
	central := st.Authority == config.ClassAuthorityCentral
	var demoted map[string]mergepolicy.Demotion
	if d.in.Demoted != nil && !central {
		demoted = d.in.Demoted(rc.Name)
	}
	var lastLive map[string]config.Class
	switch {
	case d.in.LastLive == nil:
	case central: // the platform's own classes are the proof a move to the file starts from
		lastLive = rc.Classes
	default:
		lastLive = d.in.LastLive(rc.Name)
	}
	seenClass := map[string]bool{}
	add := func(b v1alpha1.BindingStatus) {
		if dem, ok := demoted[b.Name]; ok {
			b.DemotedHash = dem.Hash
			if b.Accepted {
				b.Reason = "relaxed"
				if len(dem.Why) > 0 {
					b.Message = truncate(strings.Join(dem.Why, "; "), maxBindingMessage)
				}
			}
		}
		if cl := lastLive[b.Name]; cl.Live {
			b.LiveClass = mergepolicy.ClassJSON(cl)
		}
		stamp(&b)
		st.Classes = append(st.Classes, b)
		seenClass[b.Name] = true
	}
	var refused []string
	if o != nil {
		for _, b := range o.Bindings {
			bs := v1alpha1.BindingStatus{Name: b.Name, Mode: b.Mode, ServedMode: modeOf(rc.Classes[b.Name]), Accepted: b.Accepted, Reason: b.Reason, Message: truncate(b.Message, maxBindingMessage)}
			if b.Served {
				bs.PolicyGeneration = b.PolicyGeneration
			}
			if !b.Accepted {
				refused = append(refused, fmt.Sprintf("%s (%s)", b.Name, b.Reason))
			}
			add(bs)
		}
	}
	var file mergepolicy.Snapshot
	var settled bool
	if d.in.Settled != nil {
		file, settled = d.in.Settled(rc.Name)
	}
	held := rc.ClassAuthority == config.ClassAuthorityRepository // the file's own policies have no binding on the object
	switch {
	case held && !settled:
		for _, b := range keptRows(r.Status.Classes, rc.Classes) {
			stamp(&b)
			st.Classes = append(st.Classes, b)
		}
	case !central:
		for _, b := range fileRows(file, lastLive, rc.Classes) {
			add(b)
		}
	}
	st.ClassCount = len(st.Classes)
	if settled || !held {
		// A policy promoted once and bound no more: without a row, the next start would read the
		// promotion as a proof, and the binding added back by hand would go live over it.
		for _, p := range st.Promotions {
			if p.State == v1alpha1.PromotionRecognized && !seenClass[p.Class] && len(st.Classes) < maxClasses {
				st.Classes = append(st.Classes, v1alpha1.BindingStatus{Name: p.Class, Mode: config.ModeDisabled, ServedMode: config.ModeDisabled, Accepted: true})
			}
		}
	}
	stored := map[string][]v1alpha1.PolicyVersion{}
	for _, b := range r.Status.Classes {
		stored[b.Name] = b.Versions
	}
	for i := range st.Classes {
		b := &st.Classes[i]
		b.Versions = versionsWith(stored[b.Name], rc.Classes, b.Name, d.now)
	}
	var refusedRoutines []string
	if o != nil {
		repoLower := strings.ToLower(rc.Name)
		repoStates := d.in.RoutineStates[repoLower]
		for _, rb := range o.RoutineBindings {
			rtTasks := d.routineTasks[repoLower+"\x00"+rb.Name]
			rr, hasRR := rc.ResolvedRoutines[rb.Name]
			rtState := repoStates[rb.Name]
			window := config.DefaultBreakerWindow
			if hasRR && rr.Breaker.Window > 0 {
				window = rr.Breaker.Window
			}
			sum := upkeep.SummarizeTasks(rtTasks, window)
			promptSHA := latestTaskPromptSHA(rtTasks)
			if promptSHA == "" && hasRR {
				promptSHA = upkeep.DefaultPromptEffectiveSHA(rr.DefaultPrompt)
			}
			if promptSHA == "" {
				promptSHA = rtState.TrippedPromptSHA
			}
			if len(promptSHA) > 64 {
				promptSHA = promptSHA[:64]
			}
			bs := v1alpha1.RoutineBindingStatus{
				Name:          rb.Name,
				Mode:          rb.Mode,
				Accepted:      rb.Accepted,
				Reason:        rb.Reason,
				Message:       truncate(rb.Message, maxBindingMessage),
				PromptSHA:     promptSHA,
				BreakerState:  cmp.Or(rtState.BreakerState, upkeep.BreakerOK),
				BreakerReason: truncate(rtState.BreakerReason, 64),
				LastRunAt:     sum.LastRunAt,
				LastOutcome:   truncate(sum.LastOutcome, 64),
				OpenCount:     sum.OpenCount,
				RollingMerged: sum.RollingMerged,
				RollingClosed: sum.RollingClosed,
				RollingNoOp:   sum.RollingNoOp,
			}
			if rb.Served {
				bs.RoutineGeneration = rb.RoutineGeneration
			}
			if !rb.Accepted {
				refusedRoutines = append(refusedRoutines, fmt.Sprintf("%s (%s)", rb.Name, rb.Reason))
			}
			st.Routines = append(st.Routines, bs)
		}
	}
	var deprecated []string
	if o != nil && slices.ContainsFunc(o.Bindings, func(b resources.BindingOutcome) bool { return b.Name == "revert" }) {
		deprecated = append(deprecated, "the revert binding is deprecated: set spec.merge.autoRevert and remove the binding")
	}
	if len(rc.Schedules) > 0 || (o != nil && o.Accepted && r != nil && len(r.Spec.Schedules) > 0) {
		deprecated = append(deprecated, "spec.schedules is deprecated: run maku config migrate to convert schedules to Routine bindings")
	}
	if len(deprecated) > 0 {
		d.set(&st.Conditions, g, ConditionDeprecated, metav1.ConditionTrue, "Deprecated", strings.Join(deprecated, "; "))
	}
	if len(refused) > 0 {
		d.set(&st.Conditions, g, v1alpha1.ConditionBindingsValid, metav1.ConditionFalse, "BindingsRefused", truncate("refused: "+strings.Join(refused, ", "), maxBindingMessage))
	} else {
		d.set(&st.Conditions, g, v1alpha1.ConditionBindingsValid, metav1.ConditionTrue, "BindingsValid", "")
	}
	if len(refusedRoutines) > 0 {
		d.set(&st.Conditions, g, v1alpha1.ConditionRoutinesValid, metav1.ConditionFalse, "RoutinesRefused", truncate("refused: "+strings.Join(refusedRoutines, ", "), maxBindingMessage))
	} else {
		d.set(&st.Conditions, g, v1alpha1.ConditionRoutinesValid, metav1.ConditionTrue, "RoutinesValid", "")
	}
	for _, c := range rc.Classes { // what is served, whatever the bindings say
		if c.Live {
			st.LiveCount++
		}
	}
	d.fileConditions(&st.Conditions, g, rc.Name, true)
}

// keptRows are the stored rows for a pass that cannot say better: each serves what classes serve now.
// A last decision is this process's, so none is kept.
func keptRows(stored []v1alpha1.BindingStatus, classes map[string]config.Class) []v1alpha1.BindingStatus {
	out := slices.Clone(stored)
	for i := range out {
		out[i].ServedMode, out[i].LastDecision, out[i].LastDecisionAt = modeOf(classes[out[i].Name]), "", nil
	}
	return out
}

// fileRows is one row per binding of a repository's own file, and one per class last served live
// that no file read since binds: the platform handed it over and the file does not parse yet.
func fileRows(file mergepolicy.Snapshot, lastLive, classes map[string]config.Class) []v1alpha1.BindingStatus {
	modes := map[string]string{}
	for name := range lastLive {
		modes[name] = config.ModeLive
	}
	if file.File != nil {
		for _, b := range file.File.MergePolicies {
			modes[b.Name] = b.Mode
		}
	}
	var out []v1alpha1.BindingStatus
	for _, name := range slices.Sorted(maps.Keys(modes)) {
		b := v1alpha1.BindingStatus{Name: name, Mode: modes[name], ServedMode: modeOf(classes[name]), Accepted: true}
		if ref, ok := file.Refused[name]; ok {
			b.Accepted, b.Reason, b.Message = false, ref.Reason, truncate(ref.Message, maxBindingMessage)
		}
		out = append(out, b)
	}
	return out[:min(len(out), maxClasses)]
}

// privateCode is a served repository's PrivateCode (v4 D3, step 7 R1): True when its code is public
// or acknowledged, False with D3's sentence otherwise. A visibility that could not be read counts
// as private. The work continues either way in this release.
func (d *desirer) privateCode(cs *[]metav1.Condition, gen int64, rc *config.Repository) {
	vis := ""
	if d.in.Visibility != nil {
		vis = d.in.Visibility(rc.Name)
	}
	switch {
	case vis == "":
		d.set(cs, gen, v1alpha1.ConditionPrivateCode, metav1.ConditionUnknown, "NotChecked", "")
	case vis == "public":
		d.set(cs, gen, v1alpha1.ConditionPrivateCode, metav1.ConditionTrue, "Public", "")
	case rc.PrivateCodeAcknowledged():
		d.set(cs, gen, v1alpha1.ConditionPrivateCode, metav1.ConditionTrue, "Acknowledged", "")
	case vis == VisibilityUnknown:
		d.set(cs, gen, v1alpha1.ConditionPrivateCode, metav1.ConditionFalse, v1alpha1.ReasonUnacknowledged,
			"its visibility could not be read, so it counts as private. "+config.PrivateCodeSentence+" No new task starts until it is set")
	default:
		d.set(cs, gen, v1alpha1.ConditionPrivateCode, metav1.ConditionFalse, v1alpha1.ReasonUnacknowledged,
			"the repository is "+vis+". "+config.PrivateCodeSentence+" No new task starts until it is set")
	}
}

// configStatus sets ConfigValid and Repository.status.config for a served repository (D6, better defaults B4).
func (d *desirer) configStatus(st *v1alpha1.RepositoryStatus, gen int64, repository string) {
	var inv []repofiles.InvalidEntry
	if d.in.ConfigInvalid != nil {
		inv = d.in.ConfigInvalid(repository)
	}
	if len(inv) > 0 {
		msg := inv[0].Path + ": " + inv[0].Message
		if len(inv) > 1 {
			msg += fmt.Sprintf(" (+%d more)", len(inv)-1)
		}
		d.set(&st.Conditions, gen, v1alpha1.ConditionConfigValid, metav1.ConditionFalse, "ConfigInvalid", truncate(msg, maxBindingMessage))
	} else {
		d.set(&st.Conditions, gen, v1alpha1.ConditionConfigValid, metav1.ConditionTrue, "ConfigValid", "")
	}
	var entries []repofiles.LastValid
	if d.in.ConfigLastValid != nil {
		entries = d.in.ConfigLastValid(repository)
	}
	var out []v1alpha1.LastValidFile
	if len(entries) > 0 {
		out = make([]v1alpha1.LastValidFile, 0, min(len(entries), repofiles.MaxLastValidEntries))
		for _, e := range entries {
			if len(out) >= repofiles.MaxLastValidEntries {
				break
			}
			item := v1alpha1.LastValidFile{
				Path:    e.Path,
				BlobSHA: e.BlobSHA,
				Commit:  e.Commit,
			}
			if !e.ReadAt.IsZero() {
				t := metav1.NewTime(e.ReadAt.UTC().Truncate(time.Second))
				item.ReadAt = &t
			}
			out = append(out, item)
		}
	}
	checksState := "absent"
	if slices.ContainsFunc(inv, func(e repofiles.InvalidEntry) bool { return e.Category == repofiles.FileChecks }) {
		checksState = "invalid"
	} else if slices.ContainsFunc(entries, func(e repofiles.LastValid) bool { return e.Path == repofiles.ChecksPath }) {
		checksState = "declared"
	}
	st.Config = &v1alpha1.RepositoryConfigStatus{Checks: checksState, LastValid: out}
}

// mergePolicy computes a MergePolicy's status (B10): Accepted, and its consumers. A refused
// generation whose last good still serves says so; the consumers show which generation each one
// serves. It has no repository, so no authority, classes or file conditions.
func (d *desirer) mergePolicy(p *v1alpha1.MergePolicy) v1alpha1.MergePolicyStatus {
	o := d.outcome(resources.KindMergePolicy, p.Name)
	g := observed(o, p.Generation)
	st := v1alpha1.MergePolicyStatus{ObservedGeneration: g}
	if o != nil && !o.Accepted && o.ServedGeneration > 0 {
		d.set(&st.Conditions, g, v1alpha1.ConditionAccepted, metav1.ConditionFalse, o.Reason,
			fmt.Sprintf("serving generation %d; generation %d refused: %s", o.ServedGeneration, o.ObservedGeneration, o.Message))
	} else {
		d.accepted(&st.Conditions, g, o)
	}
	if o == nil {
		return st
	}
	for _, b := range o.Consumers {
		cs := v1alpha1.ConsumerStatus{Repository: b.Repository, Mode: b.Mode, Accepted: b.Accepted, Reason: b.Reason}
		if b.Served {
			cs.ServedGeneration = b.PolicyGeneration
		}
		if cs.Accepted && cs.ServedGeneration == g {
			st.CurrentCount++
		}
		if b.Mode == config.ModeLive && b.Served && d.servedLive(b.Repository, p.Name, b.Reason) {
			st.LiveCount++
		}
		st.Consumers = append(st.Consumers, cs)
	}
	slices.SortFunc(st.Consumers, func(a, b v1alpha1.ConsumerStatus) int { return cmp.Compare(a.Repository, b.Repository) })
	// The counts are over every consumer; the list is cut to the schema's bound, or the status
	// update would be refused and the status freeze.
	st.ConsumerCount = len(st.Consumers)
	st.Consumers = st.Consumers[:min(len(st.Consumers), maxConsumers)]
	return st
}

// servedLive reports whether a served live binding's class is live: the config says it for a
// repository it serves; else the binding's reason, held in shadow when Unchecked (CS2).
func (d *desirer) servedLive(object, policy, reason string) bool {
	if rc, ok := d.served[d.repoNames[object]]; ok {
		return rc.Classes[policy].Live
	}
	return reason != config.ReasonUnchecked
}

// routine computes a Routine's status: Accepted and its consumers. A refused generation whose
// last good still serves says so; the consumers show which generation each one serves.
func (d *desirer) routine(rt *v1alpha1.Routine) v1alpha1.RoutineStatus {
	o := d.outcome(resources.KindRoutine, rt.Name)
	g := observed(o, rt.Generation)
	st := v1alpha1.RoutineStatus{ObservedGeneration: g}
	if o != nil && !o.Accepted && o.ServedGeneration > 0 {
		d.set(&st.Conditions, g, v1alpha1.ConditionAccepted, metav1.ConditionFalse, o.Reason,
			fmt.Sprintf("serving generation %d; generation %d refused: %s", o.ServedGeneration, o.ObservedGeneration, o.Message))
	} else {
		d.accepted(&st.Conditions, g, o)
	}
	if o == nil {
		return st
	}
	for _, rb := range o.RoutineConsumers {
		repoFull := d.repoNames[rb.Repository]
		rtState := d.in.RoutineStates[repoFull][rt.Name]
		paused := rb.Paused || rtState.Paused || rtState.BreakerState == upkeep.BreakerPaused
		cs := v1alpha1.RoutineConsumerStatus{
			Repository: rb.Repository,
			Mode:       rb.Mode,
			Accepted:   rb.Accepted,
			Reason:     rb.Reason,
			Paused:     paused,
		}
		if rb.Served {
			cs.ServedGeneration = rb.RoutineGeneration
		}
		if cs.Paused {
			st.PausedCount++
		}
		if rb.Served && rb.Mode != config.RoutineModeDisabled && !cs.Paused {
			st.ActiveCount++
		}
		st.Consumers = append(st.Consumers, cs)
	}
	slices.SortFunc(st.Consumers, func(a, b v1alpha1.RoutineConsumerStatus) int { return cmp.Compare(a.Repository, b.Repository) })
	st.ConsumerCount = len(st.Consumers)
	st.Consumers = st.Consumers[:min(len(st.Consumers), maxConsumers)]
	return st
}

func (d *desirer) fileConditions(cs *[]metav1.Condition, gen int64, repository string, served bool) {
	both := func(status metav1.ConditionStatus, reason string) {
		d.set(cs, gen, ConditionRepositoryFileValid, status, reason, "")
		d.set(cs, gen, ConditionInSync, status, reason, "")
	}
	if d.in.Snapshot == nil {
		both(metav1.ConditionUnknown, "PolicyReadOff")
		return
	}
	if !served {
		both(metav1.ConditionUnknown, "NotServed")
		return
	}
	snap, ok := d.in.Snapshot(repository)
	if !ok {
		both(metav1.ConditionUnknown, "NotRead")
		return
	}
	if snap.Err == nil && !snap.HasClasses && !d.authoritative(repository) {
		// A fence-only file (factory: alone) is all a central-bound repository's file needs: the
		// central classes decide, so it is valid, and nothing in it can diverge from them.
		const msg = "the file names this factory only: the central classes decide"
		d.set(cs, gen, ConditionRepositoryFileValid, metav1.ConditionTrue, "FenceOnly", msg)
		d.set(cs, gen, ConditionInSync, metav1.ConditionTrue, "FenceOnly", msg)
		return
	}
	switch {
	case snap.Err != nil:
		d.set(cs, gen, ConditionRepositoryFileValid, metav1.ConditionFalse, "Invalid", snap.Err.Error())
	case !snap.HasClasses:
		d.set(cs, gen, ConditionRepositoryFileValid, metav1.ConditionFalse, "Invalid", "the file declares no classes")
	default:
		d.set(cs, gen, ConditionRepositoryFileValid, metav1.ConditionTrue, "Valid", fileNotes(snap))
	}
	switch {
	case snap.Err != nil || !snap.HasClasses:
		d.set(cs, gen, ConditionInSync, metav1.ConditionFalse, "FileInvalid", "the repository's file is not valid")
	case len(snap.Divergences) > 0:
		shown := snap.Divergences[:min(len(snap.Divergences), maxDivergences)]
		msg := strings.Join(shown, "; ")
		if more := len(snap.Divergences) - len(shown); more > 0 {
			msg += fmt.Sprintf("; and %d more", more)
		}
		d.set(cs, gen, ConditionInSync, metav1.ConditionFalse, "Diverges", msg)
	default:
		d.set(cs, gen, ConditionInSync, metav1.ConditionTrue, "InSync", "")
	}
}

// authoritative is whether repository's own file is its policy (cut over to repository authority).
func (d *desirer) authoritative(repository string) bool {
	rc, ok := d.served[strings.ToLower(repository)]
	return ok && d.in.Config != nil && d.in.Config.RepositoryAuthoritative(&rc)
}

// fileNotes is a valid file's message (B15): the bindings that do not resolve, in file order, cut
// at maxDivergences. The file stays valid with them.
func fileNotes(snap mergepolicy.Snapshot) string {
	var refused []string
	if snap.File != nil {
		for _, b := range snap.File.MergePolicies {
			if r, ok := snap.Refused[b.Name]; ok {
				refused = append(refused, fmt.Sprintf("binding %s: %s: %s", b.Name, r.Reason, r.Message))
			}
		}
	}
	shown := refused[:min(len(refused), maxDivergences)]
	if more := len(refused) - len(shown); more > 0 {
		shown = append(shown, fmt.Sprintf("and %d more", more))
	}
	return strings.Join(shown, "; ")
}

// versionsWith is stored with the version classes serve name in now last, first seen at now unless it
// is stored already, the oldest dropped past maxVersions or maxVersionBytes. A class that serves
// nothing, or is too long to keep, leaves them as they are.
func versionsWith(stored []v1alpha1.PolicyVersion, classes map[string]config.Class, name string, now metav1.Time) []v1alpha1.PolicyVersion {
	cl, ok := classes[name]
	if !ok {
		return stored
	}
	h := config.ShortHash(config.ResolvedHash(cl))
	if n := len(stored); n > 0 && stored[n-1].Hash == h {
		return stored
	}
	cl.Live, cl.Shadow = false, false // as the hash reads it
	v := v1alpha1.PolicyVersion{Hash: h, Class: mergepolicy.ClassJSON(cl), FirstSeen: metav1.NewTime(now.Truncate(time.Second))}
	if v.Class == "" {
		return stored
	}
	out := make([]v1alpha1.PolicyVersion, 0, len(stored)+1)
	size := len(v.Class)
	for _, s := range stored {
		if s.Hash == h {
			v = s // an edit undone: the version seen first then
			continue
		}
		size += len(s.Class)
		out = append(out, s)
	}
	for len(out) > 0 && (len(out) >= maxVersions || size > maxVersionBytes) {
		size -= len(out[0].Class)
		out = out[1:]
	}
	return append(out, v)
}

// modeOf is the mode a resolved class is served in: disabled when nothing serves.
func modeOf(cl config.Class) string {
	switch {
	case cl.Live:
		return config.ModeLive
	case cl.Shadow:
		return config.ModeShadow
	}
	return config.ModeDisabled
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func latestTaskPromptSHA(tasks []*v1alpha1.Task) string {
	var bestTime time.Time
	var bestName, bestSHA string
	for _, t := range tasks {
		if t.Spec.Routine == nil || t.Spec.Routine.PromptSHA == "" {
			continue
		}
		ts := t.CreationTimestamp.Time
		if bestSHA == "" || ts.After(bestTime) || (ts.Equal(bestTime) && t.Name < bestName) {
			bestTime = ts
			bestName = t.Name
			bestSHA = t.Spec.Routine.PromptSHA
		}
	}
	return bestSHA
}
