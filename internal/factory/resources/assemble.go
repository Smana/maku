// SPDX-License-Identifier: Apache-2.0

// Package resources turns the factory's Factory, Repository and MergePolicy objects, together
// with its config file, into the config.Config the factory reads (factory resources D5, D8, D15).
// It is pure: the controller (plan 2) and maku config validate both call it.
//
// The objects' raw specs are merged into the file's YAML map and the result goes through
// config.Parse, so defaults and validation are exactly the file's. Candidates are judged as a
// whole set, never one object on top of an incomplete base: after migration the file alone holds
// neither a catalogue nor a repository, and Parse refuses a config with no repository.
package resources

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

// Kind is one of the four resource kinds.
type Kind string

// The four resource kinds.
const (
	KindFactory     Kind = "Factory"
	KindRepository  Kind = "Repository"
	KindMergePolicy Kind = "MergePolicy"
	KindRoutine     Kind = "Routine"
)

// Object is one resource as the API server stores it: its spec raw, so a field the author
// omitted stays omitted and Parse's defaults apply exactly as they do to the file.
type Object struct {
	Kind Kind
	Name string
	// Namespace is the object's; Assemble ignores it. The controller's cache must be scoped to
	// the factory's namespace (plan 2), so every object it passes is in that namespace.
	Namespace  string
	Generation int64
	// Created is when the cluster got the object; zero for one read from a manifest.
	Created time.Time
	Spec    map[string]any
	// Catalog is a MergePolicy or Routine labelled v1alpha1.LabelCatalog "true": an unbound
	// catalog MergePolicy evaluates in shadow (MR2); an unbound catalog Routine stays inert (UP2).
	Catalog bool
}

// Refusal is why an object is not served (Accepted=False).
type Refusal struct {
	Kind    Kind
	Name    string
	Reason  string // a v1alpha1.Reason* constant
	Message string
}

// Result is what Assemble made of the file and the objects.
type Result struct {
	Config   *config.Config
	Accepted []Object  // in the order they were added
	Refused  []Refusal // sorted by Kind, then Name
	Warnings []string  // e.g. the file's catalogue keys a Factory replaces
	// Bindings are the outcomes of the served Repositories' bindings, by Repository then in list
	// order (B9). A binding that is not Accepted never refuses its Repository.
	Bindings []BindingOutcome
	// Resolved are the bindings resolved this time, for the caller to keep as Options.LastResolved.
	Resolved map[BindingKey]ResolvedClass
	// RoutineBindings are the outcomes of the served Repositories' routine bindings, by Repository
	// then in list order. A binding that is not Accepted never refuses its Repository.
	RoutineBindings []RoutineOutcome
	// ResolvedRoutines are the routine bindings resolved this time, for the caller to keep as
	// Options.LastResolvedRoutines.
	ResolvedRoutines map[BindingKey]config.ResolvedRoutine
}

// CatalogueKeys are the top-level file keys a Factory replaces (D12), in the file's spelling.
var CatalogueKeys = []string{"control", "defaults", "tiers", "templates", "caps", "budgets", "facts", "brief", "resume", "scoper", "loops", "workflows", "roles", "outcomes", "mergeGuardrails", "evaluation", "mergeDefaults"}

// candidate is one element of the candidate set: a Factory, or a Repository with its merge and
// bindings.
type candidate struct {
	factory *Object
	repo    *Object
}

func (c candidate) object() Object {
	if c.factory != nil {
		return *c.factory
	}
	return *c.repo
}

// Assemble builds the factory's config from the file and the objects (factory resources D5, D8, D15).
//
// When the file and the candidate set do not parse together, culprits are removed greedily: the
// first candidate (Repositories from the one added last, then the Factory) whose removal makes the rest
// parse is refused Invalid with the current error; when none does, the first whose removal changes Parse's
// error is (two culprits). The search starts again on what is left, at most once per candidate.
// When no removal changes anything, the whole set is refused. An error whose every line names, as
// not listed, a repository whose Repository was refused before Parse blames no candidate: it
// echoes that refusal. The Accepted objects are the ones Config is built from.
//
// An error means no servable config: the file does not read as YAML, or it does not parse once
// every candidate is refused (after migration the file alone holds no repository). Result.Refused
// and Result.Warnings are still valid with an error, so the caller reports the refusals.
//
// Assemble keeps no history. D5's "keep the last accepted version" is the caller's: it substitutes
// each refused object's last accepted spec, when it has one, and calls Assemble again.
//
// Reusable merge policies (B1-B9): a MergePolicy is judged alone and is never a candidate. A
// Repository is a candidate alone, its bindings resolved before Parse under the merged catalogue; a binding that does not resolve drops its class, or
// puts back opts' last resolved one, and never refuses the Repository (Result.Bindings).
func Assemble(file []byte, objs []Object, opts ...Options) (Result, error) {
	var opt Options
	if len(opts) > 0 {
		opt = opts[0]
	}
	// The map below keeps a duplicated switch block's last copy silently: read the raw bytes first.
	if err := config.CheckBlocks(file); err != nil {
		return Result{}, fmt.Errorf("config file: %w", err)
	}
	var base map[string]any
	if err := yaml.Unmarshal(file, &base); err != nil {
		return Result{}, fmt.Errorf("config file: %w", err)
	}
	if base == nil {
		base = map[string]any{}
	}
	// bound and bindings reach Parse only from Repository objects (ParseAssembled admits them):
	// the file's own entries are refused them here, as Parse refuses them in a file alone.
	if list, ok := base["repositories"].([]any); ok {
		for _, e := range list {
			entry, _ := e.(map[string]any)
			for _, k := range []string{"bound", "bindings"} {
				if _, ok := entry[k]; ok {
					return Result{}, fmt.Errorf("config file: %s: bound and bindings are set by the factory from Repository objects: bind policies in a Repository's mergePolicies", str(entry, "name"))
				}
			}
		}
	}
	name, _ := base["factory"].(string)

	var res Result
	refusedRepos := map[string]bool{} // the repositories of the Repositories refused before Parse
	refuse := func(o Object, reason, format string, a ...any) {
		res.Refused = append(res.Refused, Refusal{Kind: o.Kind, Name: o.Name, Reason: reason, Message: fmt.Sprintf(format, a...)})
		if o.Kind == KindRepository {
			refusedRepos[strings.ToLower(str(o.Spec, "repository"))] = true
		}
	}
	refuseInvalid := func(c candidate, msg string) { refuse(c.object(), v1alpha1.ReasonInvalid, "%s", msg) }

	set, policies, routines := structural(base, name, objs, refuse)
	tryParse := func(set []candidate) (*config.Config, []string, resolution, error) {
		return assemble(base, set, policies, routines, opt)
	}

	cfg, warnings, rs, err := tryParse(set)
	for err != nil && len(set) > 0 {
		cur := err.Error()
		// An error that only names repositories whose Repository was refused before Parse echoes
		// those refusals: no candidate is at fault, and blaming the Factory would refuse the whole
		// catalogue over a window that clears on its own (Flux's apply-then-prune). The error
		// stands as is, and the caller keeps the config it serves.
		if echoesRefusals(errLines(cur), refusedRepos) {
			break
		}
		// Success first: a removal that makes Parse succeed names the culprit. Only when none
		// does, the first removal that changes the error does (two culprits). Judging by a
		// changed error alone would blame a pair whose message merely depends on a bad Factory.
		// A removal that drops one of the current error's lines names its culprit before one that
		// merely changes the text: removing a pair adds "not a listed repository" lines and keeps
		// every old one, so it is never blamed for a bad Factory (#448).
		culprit, dropped, changed := -1, -1, -1
		curLines := errLines(cur)
		for _, i := range newestFirst(set) {
			_, _, _, e := tryParse(slices.Concat(set[:i:i], set[i+1:]))
			if e == nil {
				culprit = i
				break
			}
			if dropped < 0 && !containsAll(errLines(e.Error()), curLines) {
				dropped = i
			}
			if changed < 0 && e.Error() != cur {
				changed = i
			}
		}
		if culprit < 0 {
			culprit = dropped
		}
		if culprit < 0 {
			culprit = changed
		}
		if culprit < 0 {
			for _, c := range set {
				refuseInvalid(c, cur)
			}
			set = nil
		} else {
			refuseInvalid(set[culprit], cur)
			factoryOut := set[culprit].factory != nil
			set = slices.Concat(set[:culprit:culprit], set[culprit+1:])
			if factoryOut {
				// Without the Factory the file may hold no catalogue: what then fails is that, not
				// the pairs, which stay unrefused. The caller puts the Factory's last good back.
				cfg, warnings, rs, err = tryParse(set)
				if err != nil {
					break
				}
			}
		}
		cfg, warnings, rs, err = tryParse(set)
	}

	for _, c := range set {
		res.Accepted = append(res.Accepted, c.object())
	}
	res.Accepted = append(res.Accepted, rs.accepted...)
	res.Refused = append(res.Refused, rs.refused...)
	slices.SortFunc(res.Refused, func(a, b Refusal) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	})
	res.Bindings, res.Resolved = rs.bindings, rs.resolved
	res.RoutineBindings, res.ResolvedRoutines = rs.routineBindings, rs.resolvedRoutines
	if cfg != nil {
		cfg.Policies = rs.policies
		if rs.routines != nil {
			cfg.ServedRoutines = make(map[string]config.ServedRoutine, len(rs.routines))
			for k, v := range rs.routines {
				cfg.ServedRoutines[k] = config.ServedRoutine{
					Spec:       v.Spec,
					Generation: v.Generation,
					Catalog:    v.Catalog,
				}
			}
		}
		for i := range cfg.Repositories {
			repoLower := strings.ToLower(cfg.Repositories[i].Name)
			if rr := rs.repoRoutines[repoLower]; len(rr) > 0 {
				cfg.Repositories[i].ResolvedRoutines = rr
			}
			if ui := rs.repoUIRoutines[repoLower]; len(ui) > 0 {
				cfg.Repositories[i].UIRoutines = ui
			}
		}
	}
	res.Config, res.Warnings = cfg, append(res.Warnings, warnings...)
	return res, err
}

// newestFirst is the order set's candidates are blamed in: the Repositories from the one added last, so
// that one already served never pays for one just added, then the Factory. Those with no creation time,
// read from manifests, go by name.
func newestFirst(set []candidate) []int {
	order := make([]int, len(set))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		x, y := set[a].repo, set[b].repo
		if x == nil || y == nil {
			return boolInt(x == nil) - boolInt(y == nil)
		}
		return y.Created.Compare(x.Created)
	})
	return order
}

// errLines are the lines of Parse's joined error, the "config: " prefix of the first one removed:
// it is on whichever line comes first, so it would make one error's line differ from itself.
func errLines(msg string) []string {
	return strings.Split(strings.TrimPrefix(msg, "config: "), "\n")
}

// unlisted is a Parse line naming a repository the config does not list: control.repository,
// runlore.repository, api.systemRepositories and the sponsored lists all say it this way.
var unlisted = regexp.MustCompile(`"([^"]+)" is not a listed repository`)

// echoesRefusals is true when every line names, as not listed, a repository refused before Parse.
func echoesRefusals(lines []string, refused map[string]bool) bool {
	if len(refused) == 0 {
		return false
	}
	for _, l := range lines {
		m := unlisted.FindStringSubmatch(l)
		if m == nil || !refused[strings.ToLower(m[1])] {
			return false
		}
	}
	return true
}

// containsAll is true when every element of want is in have.
func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

// structural applies the refusals that need no Parse and returns the candidate set (Repositories
// sorted by name, then the Factory), the MergePolicies, and the Routines, each sorted by name.
func structural(base map[string]any, name string, objs []Object, refuse func(Object, string, string, ...any)) ([]candidate, []Object, []Object) {
	var factories, repos, policies, routines []Object
	for _, o := range objs {
		switch o.Kind {
		case KindFactory:
			factories = append(factories, o)
		case KindRepository:
			repos = append(repos, o)
		case KindMergePolicy:
			policies = append(policies, o)
		case KindRoutine:
			routines = append(routines, o)
		}
	}
	slices.SortFunc(policies, func(a, b Object) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(routines, func(a, b Object) int { return cmp.Compare(a.Name, b.Name) })

	// Factories: only this factory's, and only the first by name.
	var factory *Object
	slices.SortFunc(factories, func(a, b Object) int { return cmp.Compare(a.Name, b.Name) })
	for _, f := range factories {
		switch {
		case f.Name != name:
			refuse(f, v1alpha1.ReasonNotThisFactory, "this factory is %q, not %q", name, f.Name)
		case hasLearningKey(f.Spec):
			refuse(f, v1alpha1.ReasonInvalid, "%s: delete it from %s/%s", config.ErrLearningRemoved, f.Kind, f.Name)
		case factory != nil:
			refuse(f, v1alpha1.ReasonNotThisFactory, "Factory %q already sets the catalogue", factory.Name)
		default:
			f := f
			factory = &f
		}
	}

	// Repositories: this factory's, not already in the file.
	fileRepos := fileRepositoryNames(base)
	slices.SortFunc(repos, func(a, b Object) int { return cmp.Compare(a.Name, b.Name) })
	var set []candidate
	for _, r := range repos {
		repository := str(r.Spec, "repository")
		switch {
		case str(r.Spec, "factoryRef") != name:
			refuse(r, v1alpha1.ReasonNotThisFactory, "this factory is %q, not %q", name, str(r.Spec, "factoryRef"))
		case fileRepos[strings.ToLower(repository)]:
			refuse(r, v1alpha1.ReasonDefinedTwice, "the config file already defines %s", repository)
		case hasLearningKey(r.Spec):
			refuse(r, v1alpha1.ReasonInvalid, "%s: delete it from %s/%s", config.ErrLearningRemoved, r.Kind, r.Name)
		default:
			r := r
			set = append(set, candidate{repo: &r})
		}
	}
	if factory != nil {
		set = append(set, candidate{factory: factory})
	}
	return set, policies, routines
}

// fileRepositoryNames lowercases the names of the file's repositories, in both shapes.
func fileRepositoryNames(base map[string]any) map[string]bool {
	names := map[string]bool{}
	if list, ok := base["repositories"].([]any); ok {
		for _, e := range list {
			if m, ok := e.(map[string]any); ok {
				names[strings.ToLower(str(m, "name"))] = true
			}
		}
	}
	switch v := base["repository"].(type) {
	case string:
		names[strings.ToLower(v)] = true
	case map[string]any:
		names[strings.ToLower(str(v, "name"))] = true
	}
	return names
}

// assemble merges set into a copy of base, resolving the Repositories' bindings against the
// policies and routines, and parses it.
func assemble(base map[string]any, set []candidate, policies, routines []Object, opts Options) (*config.Config, []string, resolution, error) {
	m, warnings, rs, err := merge(base, set, policies, routines, opts)
	if err != nil {
		return nil, nil, rs, err
	}
	c, err := parseMap(m, opts.ConfigDir)
	return c, warnings, rs, err
}

// merge builds one map from a deep copy of base and the set: the Factory first, since resolving a
// binding reads the merged catalogue (plan PR7), then each Repository's entry.
func merge(base map[string]any, set []candidate, policies, routines []Object, opts Options) (map[string]any, []string, resolution, error) {
	var rs resolution
	m, err := cloneMap(base)
	if err != nil {
		return nil, nil, rs, err
	}
	var warnings []string
	set = slices.Clone(set)
	slices.SortStableFunc(set, func(a, b candidate) int { return cmp.Compare(boolInt(a.factory == nil), boolInt(b.factory == nil)) })
	var ctx config.PolicyContext
	var ctxErr error
	read := false
	readContext := func() {
		read = true
		if ctx, ctxErr = policyContext(m); ctxErr == nil {
			judgePolicies(policies, ctx, &rs)
			judgeRoutines(routines, routineConfigContext(m, ctx), &rs)
		}
	}
	for _, c := range set {
		if c.factory == nil && !read {
			readContext()
		}
		if c.factory != nil {
			f := c.factory
			for _, k := range CatalogueKeys {
				if _, ok := m[k]; ok {
					delete(m, k)
					warnings = append(warnings, fmt.Sprintf("%s in the file is ignored: Factory %s sets the catalogue", k, f.Name))
				}
			}
			for k, v := range f.Spec {
				switch k {
				case "prices":
					meter, _ := m["meter"].(map[string]any)
					if meter == nil {
						meter = map[string]any{}
					}
					meter["prices"] = v
					m["meter"] = meter
				case "triage":
					triage, _ := m["triage"].(map[string]any)
					if sub, ok := v.(map[string]any); ok {
						if triage == nil {
							triage = map[string]any{}
						}
						for tk, tv := range sub {
							triage[tk] = tv
						}
						m["triage"] = triage
					} else {
						m["triage"] = v
					}
				default:
					m[k] = v
				}
			}
			continue
		}
		entry := map[string]any{"name": str(c.repo.Spec, "repository")}
		for _, k := range []string{"maintainers", "triggerLabel", "checks", "schedules", "workflow", "classAuthority", "privateCode", "screenshots", "access", "runtime"} {
			if v, ok := c.repo.Spec[k]; ok {
				entry[k] = v
			}
		}
		if err := boundEntry(entry, *c.repo, m, ctx, ctxErr, opts, &rs); err != nil {
			return nil, nil, rs, err
		}
		list, _ := m["repositories"].([]any)
		m["repositories"] = append(list, entry)
	}
	if !read { // no Repository: the policies are still judged
		readContext()
	}
	// The spec values are shared with the caller's objects; round-trip so nothing is aliased.
	m, err = cloneMap(m)
	return m, warnings, rs, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// boundEntry fills a Repository's entry (plan Task 8): its merge as written (Parse applies
// mergeDefaults), its resolved classes, its bound names and its bindings as written. When the
// policy context does not decode, no binding resolves, and Parse refuses the Factory.
func boundEntry(entry map[string]any, r Object, m map[string]any, ctx config.PolicyContext, ctxErr error, opts Options, rs *resolution) error {
	if v, ok := r.Spec["merge"]; ok {
		entry["merge"] = v
	}
	classes := map[string]config.Class{}
	var implied []config.Binding
	if ctxErr == nil {
		refused := map[string]bool{}
		for _, f := range rs.refused {
			refused[f.Name] = true
		}
		defaults, _ := m["mergeDefaults"].(map[string]any)
		classes, implied = resolveBindings(r, defaults, ctx, refused, opts, rs)
	}
	raw, err := json.Marshal(classes)
	if err != nil {
		return err
	}
	var cm map[string]any
	if err := json.Unmarshal(raw, &cm); err != nil {
		return err
	}
	entry["classes"] = cm
	v, ok := r.Spec["mergePolicies"]
	var boundNames []string
	if ok || len(implied) > 0 {
		// The catalog's implied bindings follow the Repository's own (MR2): a binding names them, so
		// the rules that read Bound and Bindings see them. A list that does not decode stays as
		// written, and Parse refuses it.
		if list, isList := v.([]any); isList || v == nil {
			for _, b := range implied {
				list = append(list, map[string]any{"name": b.Name, "mode": b.Mode})
			}
			v = list
		}
		entry["bindings"] = v
		var bound []any
		if list, ok := v.([]any); ok {
			for _, b := range list {
				if b, ok := b.(map[string]any); ok {
					bound = append(bound, b["name"])
					if name, _ := b["name"].(string); name != "" {
						boundNames = append(boundNames, name)
					}
				}
			}
		}
		entry["bound"] = bound
	}
	if ctxErr == nil {
		defaults, _ := m["mergeDefaults"].(map[string]any)
		kept, validShape := resolveRoutines(r, routineConfigContext(m, ctx), mergeOf(r, defaults), classes, boundNames, opts, rs)
		if !validShape {
			entry["routines"] = r.Spec["routines"]
		} else if len(kept) > 0 {
			rawRoutines, err := toRoutineAnySlice(kept)
			if err != nil {
				return err
			}
			entry["routines"] = rawRoutines
		}
	} else if rawRoutines, hasRoutines := r.Spec["routines"]; hasRoutines {
		entry["routines"] = rawRoutines
	}
	return nil
}

// cloneMap deep-copies m through YAML, which is enough at these sizes.
func cloneMap(m map[string]any) (map[string]any, error) {
	b, err := yaml.Marshal(m)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := yaml.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func parseMap(m map[string]any, configDir string) (*config.Config, error) {
	b, err := yaml.Marshal(m)
	if err != nil {
		return nil, err
	}
	return config.ParseAssembledInDir(b, configDir)
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func hasLearningKey(spec map[string]any) bool {
	_, ok := spec["learning"]
	return ok
}
