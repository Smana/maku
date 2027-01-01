// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/policyview"
	"github.com/Smana/maku/internal/factory/resources"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// config is `maku config`: offline, it splits a factory config file into the Factory, Repository
// and MergePolicy manifests (migrate) and checks manifests against a config file the way the
// factory would (validate).
func (r Maku) config(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("config migrate or validate\n%s", makuUsage)
	}
	verb, args := args[0], args[1:]
	if verb == "export" {
		if slices.ContainsFunc(args, func(a string) bool {
			return a == "--routines" || strings.HasPrefix(a, "--routines=")
		}) {
			return r.configExportRoutines(ctx, args)
		}
		return r.policy(ctx, append([]string{verb}, args...))
	}
	if verb == "check" {
		return r.policy(ctx, append([]string{verb}, args...))
	}
	if verb == "migrate" && len(args) > 0 && (args[0] == "export" || args[0] == "check") {
		return r.policy(ctx, args)
	}
	fs := flag.NewFlagSet("config "+verb, flag.ContinueOnError)
	switch verb {
	case "migrate":
		from := fs.String("from", "", "the factory config file")
		var manifests manifestList
		fs.Var(&manifests, "manifests", "removed: the per-repository MergePolicy is gone (B8)")
		ns := fs.String("namespace", "agent-system", "the namespace of the manifests")
		outDir := fs.String("out", "", "write each manifest (<kind>-<name>.yaml, including routine-<name>.yaml) to this directory instead of stdout")
		residual := fs.String("residual", "", "write the config file without the migrated keys here, once the conversion is proved")
		force := fs.Bool("force", false, "replace existing --residual or --out files")
		if _, err := flags(fs, args); err != nil {
			return err
		}
		if len(manifests) > 0 {
			return errors.New("config migrate: --manifests: " + resources.ErrPerRepositoryRemoved)
		}
		if *from == "" {
			return errors.New("config migrate: --from is required")
		}
		if *residual != "" && samePath(*residual, *from) {
			return errors.New("config migrate: --residual is the --from file: write the residual beside it")
		}
		if *residual != "" && !*force {
			if _, err := os.Stat(*residual); err == nil {
				return fmt.Errorf("config migrate: %s exists: --force replaces it", *residual)
			}
		}
		raw, err := os.ReadFile(filepath.Clean(*from))
		if err != nil {
			return fmt.Errorf("config migrate: %w", err)
		}
		// The factory refuses the single-repository shape (R7) and the workflow settings release N
		// warned about (WF13); migrate still converts both.
		if raw, err = resources.Upgrade(raw); err != nil {
			return fmt.Errorf("config migrate: %w", err)
		}
		before, err := config.Parse(raw)
		if err != nil {
			return fmt.Errorf("config migrate: %w", err)
		}
		out, file, err := resources.Migrate(raw, *ns)
		if err != nil {
			return fmt.Errorf("config migrate: %w", err)
		}
		objs, err := resources.Decode(out)
		if err != nil {
			return fmt.Errorf("config migrate: %w", err)
		}
		if hasLegacySchedules(before.Repos()) {
			objs, err = migrateSchedulesIntoObjects(before.Repos(), objs, *ns)
			if err != nil {
				return fmt.Errorf("config migrate: %w", err)
			}
			out, err = resources.Encode(objs)
			if err != nil {
				return fmt.Errorf("config migrate: %w", err)
			}
		}
		after, err := resources.Assemble(file, objs)
		if err != nil {
			return fmt.Errorf("config migrate: the converted objects: %w", err)
		}
		if err := printRefusals(r.Out, after); err != nil {
			return err
		}
		if len(after.Refused) > 0 {
			return fmt.Errorf("config migrate: the factory would refuse %d converted objects", len(after.Refused))
		}
		if refusedRoutines := refusedRoutineBindings(r.Out, after); refusedRoutines > 0 {
			return fmt.Errorf("config migrate: %d converted routine bindings refused", refusedRoutines)
		}
		// B17: the converter proves it, or writes nothing.
		if d := resources.Equal(before, after.Config); len(d) > 0 {
			for _, line := range d {
				if _, err := fmt.Fprintf(r.Out, "changed: %s\n", line); err != nil {
					return err
				}
			}
			return fmt.Errorf("config migrate: the conversion would change %d resolved settings: nothing written", len(d))
		}
		if *residual != "" {
			resClean := filepath.Clean(*residual)
			if info, err := os.Stat(resClean); err == nil && info.IsDir() {
				return fmt.Errorf("config migrate: --residual %s is a directory", resClean)
			}
			root, err := os.OpenRoot(filepath.Dir(resClean))
			if err != nil {
				return fmt.Errorf("config migrate: --residual: %w", err)
			}
			_ = root.Close()
		}
		if *outDir != "" {
			dirClean := filepath.Clean(*outDir)
			info, err := os.Stat(dirClean)
			switch {
			case err == nil && !info.IsDir():
				return fmt.Errorf("config migrate: --out %s is not a directory", dirClean)
			case err != nil && !errors.Is(err, os.ErrNotExist):
				return fmt.Errorf("config migrate: --out %s: %w", dirClean, err)
			case err == nil && !*force:
				root, err := os.OpenRoot(dirClean)
				if err != nil {
					return fmt.Errorf("config migrate: --out %s: %w", dirClean, err)
				}
				for _, obj := range objs {
					fname := manifestFileName(obj)
					if _, err := root.Stat(fname); err == nil {
						_ = root.Close()
						return fmt.Errorf("config migrate: %s exists: --force replaces it", filepath.Join(dirClean, fname))
					}
				}
				_ = root.Close()
			}
			var summary bytes.Buffer
			if err := writeMigratedDir(&summary, dirClean, objs); err != nil {
				return err
			}
			if *residual != "" {
				if err := writeAtomic(filepath.Clean(*residual), file); err != nil {
					return fmt.Errorf("config migrate: %w", err)
				}
			}
			_, err = r.Out.Write(summary.Bytes())
			return err
		}
		if *residual != "" {
			if err := writeAtomic(filepath.Clean(*residual), file); err != nil {
				return fmt.Errorf("config migrate: %w", err)
			}
		}
		_, err = r.Out.Write(out)
		return err
	case "validate":
		cfgPath := fs.String("config", "", "the factory config file")
		var base manifestList
		fs.Var(&base, "base", "the manifests before the change, for each changed policy's consumers; repeatable, with --base-config")
		baseConfig := fs.String("base-config", "", "with --base: the config file the base manifests are served over")
		baseRef := fs.String("base-ref", "", "a git ref (e.g. origin/main): the base is --config and each manifest as committed there")
		resolved := fs.Bool("resolved", false, "print each repository's resolved classes as JSON on stdout, and everything else on stderr")
		unchanged := fs.Bool("expect-unchanged", false, "with a base: fail when any resolved class differs from the base's")
		allowRefused := fs.Bool("allow-refused-bindings", false, "print a binding that does not resolve as a warning instead of failing")
		pos, err := flags(fs, args)
		if err != nil {
			return err
		}
		if *cfgPath == "" || len(pos) == 0 {
			return errors.New("config validate: --config and at least one manifest file are required")
		}
		switch {
		case len(base) > 0 && *baseRef != "":
			return errors.New("config validate: --base or --base-ref, not both")
		case len(base) > 0 && *baseConfig == "":
			return errors.New("config validate: --base needs --base-config, the file the base is served over: a catalogue change shows only against it")
		case *unchanged && len(base) == 0 && *baseRef == "":
			return errors.New("config validate: --expect-unchanged compares with --base or --base-ref")
		}
		info := r.Out // with --resolved, stdout is the JSON alone
		if *resolved {
			info = r.Err
		}
		file, err := os.ReadFile(filepath.Clean(*cfgPath))
		if err != nil {
			return fmt.Errorf("config validate: %w", err)
		}
		objs, err := readManifests(pos)
		if err != nil {
			return fmt.Errorf("config validate: %w", err)
		}
		// An error means no servable config; its refusals are still printed first.
		res, assembleErr := resources.Assemble(file, objs)
		warnings := res.Warnings
		if res.Config != nil {
			warnings = slices.Concat(warnings, res.Config.Warnings) // what the factory logs when it starts
		}
		for _, w := range warnings {
			if _, err := fmt.Fprintf(info, "warning: %s\n", w); err != nil {
				return err
			}
		}
		if err := printRefusals(info, res); err != nil {
			return err
		}
		if assembleErr != nil {
			return fmt.Errorf("config validate: %w", assembleErr)
		}
		if len(res.Refused) > 0 {
			return fmt.Errorf("config validate: %d refused", len(res.Refused))
		}
		if len(base) > 0 || *baseRef != "" {
			baseFile, baseObjs, err := readBase(*baseConfig, base, *baseRef, *cfgPath, pos)
			if err != nil {
				return fmt.Errorf("config validate: the base: %w", err)
			}
			if err := blastRadius(info, baseFile, baseObjs, res, *unchanged); err != nil {
				return err
			}
		}
		over, err := guardrailLines(info, res)
		if err != nil {
			return err
		}
		refused, err := refusedBindings(info, res, *allowRefused)
		if err != nil {
			return err
		}
		switch {
		case over > 0 && refused > 0:
			return fmt.Errorf("config validate: %d bindings over a guardrail, %d refused", over, refused)
		case over > 0:
			return fmt.Errorf("config validate: %d bindings over a guardrail", over)
		case refused == 1:
			return errors.New("config validate: 1 binding refused")
		case refused > 0:
			return fmt.Errorf("config validate: %d bindings refused", refused)
		}
		if *resolved {
			return r.printResolved(res.Config)
		}
		_, err = fmt.Fprintf(r.Out, "ok: %d accepted\n", len(res.Accepted))
		return err
	}
	return fmt.Errorf("config: unknown verb %q\n%s", verb, makuUsage)
}

// readManifests decodes manifest files, strictly, into one object list.
func readManifests(paths []string) ([]resources.Object, error) {
	docs := make([]string, 0, len(paths))
	for _, p := range paths {
		raw, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			return nil, err
		}
		docs = append(docs, string(raw))
	}
	return resources.Decode([]byte(strings.Join(docs, "---\n")))
}

// printRefusals prints each refused object as validate does.
func printRefusals(out io.Writer, res resources.Result) error {
	for _, f := range res.Refused {
		if _, err := fmt.Fprintf(out, "%s/%s: %s: %s\n", f.Kind, f.Name, f.Reason, f.Message); err != nil {
			return err
		}
	}
	return nil
}

// blastRadius prints each changed policy's consumers against the base manifests (B11, Q5): live
// consumers first, each relaxation of a live one marked LIVE. With unchanged, any resolved class
// that differs from the base's is an error.
func blastRadius(out io.Writer, file []byte, objs []resources.Object, next resources.Result, unchanged bool) error {
	base, err := resources.Assemble(file, objs)
	if err != nil {
		return fmt.Errorf("config validate: --base: %w", err)
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0) // buffered: Flush returns the write error
	for _, p := range policyview.Impact(base, next) {
		gen := ""
		if p.BaseGeneration != 0 || p.Generation != 0 {
			gen = fmt.Sprintf(" (generation %d -> %d)", p.BaseGeneration, p.Generation)
		}
		_, _ = fmt.Fprintf(w, "MergePolicy %s%s:\n", p.Policy, gen)
		for _, c := range p.Consumers {
			mark, change, result := "", c.Change, "resolves"
			if len(c.Why) > 0 {
				change += ": " + strings.Join(c.Why, "; ")
			}
			if c.Mode == config.ModeLive && c.Change == mergepolicy.KindRelaxation {
				mark = "LIVE "
			}
			switch {
			case !c.Resolves:
				result = "refused: " + c.Reason
			case c.Reason != "":
				result = "served in " + c.ServedMode + ": " + c.Reason
			}
			_, _ = fmt.Fprintf(w, "  %s%s\t%s\t%s\t%s\n", mark, c.Repository, c.Mode, change, result)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if !unchanged {
		return nil
	}
	if base.Config == nil || next.Config == nil {
		return errors.New("config validate: --expect-unchanged: no config to compare")
	}
	d := resources.Equal(base.Config, next.Config)
	for _, line := range d {
		if _, err := fmt.Fprintf(out, "changed: %s\n", line); err != nil {
			return err
		}
	}
	if len(d) > 0 {
		return fmt.Errorf("config validate: %d resolved settings differ from the base", len(d))
	}
	return nil
}

// readBase is the base a change is compared with: --base-config and --base, or, with ref, the
// config file and each manifest as committed at ref (git show), so CI compares with origin/main
// without copying it.
func readBase(cfgPath string, paths []string, ref, nextCfg string, nextPaths []string) ([]byte, []resources.Object, error) {
	if ref == "" {
		file, err := os.ReadFile(filepath.Clean(cfgPath))
		if err != nil {
			return nil, nil, err
		}
		objs, err := readManifests(paths)
		return file, objs, err
	}
	file, err := gitShow(ref, nextCfg)
	if err != nil {
		return nil, nil, err
	}
	docs := make([]string, 0, len(nextPaths))
	for _, p := range nextPaths {
		b, err := gitShow(ref, p)
		if err != nil {
			return nil, nil, err
		}
		docs = append(docs, string(b))
	}
	objs, err := resources.Decode([]byte(strings.Join(docs, "---\n")))
	return file, objs, err
}

// gitShow is path's content at ref, read from the repository path is in.
func gitShow(ref, path string) ([]byte, error) {
	if strings.HasPrefix(ref, "-") {
		return nil, fmt.Errorf("--base-ref %q is not a ref", ref)
	}
	p := filepath.Clean(path)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", filepath.Dir(p), "show", ref+":./"+filepath.Base(p)) //nolint:gosec // a ref and a path the developer named, no shell
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git show %s:%s: %w: %s", ref, path, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// guardrailLines prints one line per binding over a guardrail (Q10, PR10) and, with guardrails
// set and none over, how many bindings are within. It returns how many are over.
func guardrailLines(out io.Writer, res resources.Result) (int, error) {
	over, within := 0, 0
	for _, b := range res.Bindings {
		switch {
		case b.Reason == config.ReasonGuardrailMismatch:
			over++
			msg := strings.TrimPrefix(b.Message, "class "+b.Name+": ")
			if _, err := fmt.Fprintf(out, "guardrail: Repository/%s %s: %s\n", b.Repository, b.Name, msg); err != nil {
				return over, err
			}
		case b.Accepted:
			within++
		}
	}
	if over == 0 && res.Config != nil && !reflect.ValueOf(res.Config.MergeGuardrails).IsZero() {
		_, err := fmt.Fprintf(out, "guardrails: %d bindings within\n", within)
		return 0, err
	}
	return over, nil
}

// refusedBindings prints each binding that does not resolve, other than one over a guardrail
// (guardrailLines prints those), with its reason: such a binding drops its class without refusing an
// object (B9), so the objects alone would read as accepted. It returns how many fail the run: none
// with allow, which prints each as a warning.
func refusedBindings(out io.Writer, res resources.Result, allow bool) (int, error) {
	n := 0
	for _, b := range res.Bindings {
		if b.Accepted || b.Reason == config.ReasonGuardrailMismatch {
			continue
		}
		prefix := "binding: "
		if allow {
			prefix = "warning: binding: "
		} else {
			n++
		}
		if _, err := fmt.Fprintf(out, "%sRepository/%s %s: %s: %s\n", prefix, b.Repository, b.Name, b.Reason, b.Message); err != nil {
			return n, err
		}
	}
	return n, nil
}

// printResolved prints each repository's resolved classes as JSON, sorted by repository and
// class: the snapshot a migration pull request keeps unchanged.
func (r Maku) printResolved(c *config.Config) error {
	out := map[string]map[string]config.Class{}
	for _, rc := range c.Repos() {
		out[rc.Name] = rc.Classes
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(r.Out, "%s\n", b)
	return err
}

// writeAtomic writes b to p, 0600, through an os.Root on p's directory, so the file stays in the
// directory the developer named: a temporary file beside p, renamed over it, so a failed write
// never leaves p half written.
func writeAtomic(p string, b []byte) error {
	root, err := os.OpenRoot(filepath.Dir(p))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	tmp := fmt.Sprintf(".%s.%d.tmp", filepath.Base(p), os.Getpid())
	if err := root.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := root.Rename(tmp, filepath.Base(p)); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	return nil
}

// samePath reports whether a and b name one file: the same cleaned absolute path, or the same file
// on disk.
func samePath(a, b string) bool {
	x, err1 := filepath.Abs(a)
	y, err2 := filepath.Abs(b)
	if err1 == nil && err2 == nil && x == y {
		return true
	}
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

func hasLegacySchedules(repos []config.Repository) bool {
	for _, repo := range repos {
		if len(repo.Schedules) > 0 {
			return true
		}
	}
	return false
}

func migrateSchedulesIntoObjects(repos []config.Repository, objs []resources.Object, ns string) ([]resources.Object, error) {
	routines, repoBindings, err := resources.MigrateSchedules(repos)
	if err != nil {
		return nil, err
	}
	for i := range objs {
		if objs[i].Kind != resources.KindRepository {
			continue
		}
		repoName, _ := objs[i].Spec["repository"].(string)
		bindings := lookupRepoBindings(repoBindings, repoName)
		if len(bindings) > 0 {
			rawBindings, err := toJSONAnySlice(bindings)
			if err != nil {
				return nil, err
			}
			if existing, ok := objs[i].Spec["routines"].([]any); ok {
				objs[i].Spec["routines"] = append(existing, rawBindings...)
			} else {
				objs[i].Spec["routines"] = rawBindings
			}
		}
		delete(objs[i].Spec, "schedules")
	}
	for _, rt := range routines {
		specMap, err := toJSONMap(rt.Spec.RoutineSpec)
		if err != nil {
			return nil, err
		}
		objs = append(objs, resources.Object{
			Kind:      resources.KindRoutine,
			Name:      rt.Name,
			Namespace: ns,
			Spec:      specMap,
		})
	}
	return objs, nil
}

func lookupRepoBindings(byRepo map[string][]config.RoutineBinding, repoName string) []config.RoutineBinding {
	if b, ok := byRepo[repoName]; ok {
		return b
	}
	for k, b := range byRepo {
		if strings.EqualFold(k, repoName) {
			return b
		}
	}
	return nil
}

func toJSONAnySlice(v any) ([]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out []any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func toJSONMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func refusedRoutineBindings(out io.Writer, res resources.Result) int {
	n := 0
	for _, rb := range res.RoutineBindings {
		if rb.Accepted {
			continue
		}
		n++
		_, _ = fmt.Fprintf(out, "routine binding: Repository/%s %s: %s: %s\n", rb.Repository, rb.Name, rb.Reason, rb.Message)
	}
	return n
}

func manifestFileName(obj resources.Object) string {
	return strings.ToLower(string(obj.Kind)) + "-" + obj.Name + ".yaml"
}

func writeMigratedDir(out io.Writer, dir string, objs []resources.Object) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("config migrate: %w", err)
	}
	written := make([]string, 0, len(objs))
	for _, obj := range objs {
		b, err := resources.Encode([]resources.Object{obj})
		if err != nil {
			return fmt.Errorf("config migrate: %w", err)
		}
		path := filepath.Join(dir, manifestFileName(obj))
		if err := writeAtomic(path, b); err != nil {
			return fmt.Errorf("config migrate: %w", err)
		}
		written = append(written, path)
	}
	_, err := fmt.Fprintf(out, "equivalent: %d manifests written to %s (%s)\n", len(written), dir, strings.Join(written, ", "))
	return err
}

func (r Maku) configExportRoutines(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("config export", flag.ContinueOnError)
	routines := fs.Bool("routines", false, "export UI-managed routine bindings from ConfigMap "+upkeep.BindingsConfigMap)
	ns := fs.String("namespace", "", "the factory namespace (default: the kubeconfig context's)")
	kubeconfig := fs.String("kubeconfig", "", "the kubeconfig (default: KUBECONFIG, then ~/.kube/config)")
	kubecontext := fs.String("context", "", "the kubeconfig context (default: its current one)")
	repoFilter := fs.String("repository", "", "export only this repository (owner/name)")
	fileFlag := fs.String("file", "", "read ConfigMap YAML or JSON from a file instead of the cluster")
	pos, err := flags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New("config export --routines: nothing is positional")
	}
	if !*routines {
		return r.policy(ctx, append([]string{"export"}, args...))
	}

	var cm corev1.ConfigMap
	var targetNS string
	if *fileFlag != "" {
		raw, err := os.ReadFile(filepath.Clean(*fileFlag))
		if err != nil {
			return fmt.Errorf("config export --routines: %w", err)
		}
		if err := yaml.UnmarshalStrict(raw, &cm); err != nil {
			return fmt.Errorf("config export --routines: %w", err)
		}
		targetNS = cmp.Or(*ns, cm.Namespace, "agent-system")
	} else {
		kube := r.Kube
		if kube == nil {
			kube = kubeCluster
		}
		c, ctxNS, err := kube(*kubeconfig, *kubecontext)
		if err != nil {
			return fmt.Errorf("config export --routines: %w", err)
		}
		targetNS = cmp.Or(*ns, ctxNS, "agent-system")
		err = c.Client.Get(ctx, client.ObjectKey{Namespace: targetNS, Name: upkeep.BindingsConfigMap}, &cm)
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("config export --routines: %w", err)
		}
	}

	byRepo, err := upkeep.DecodeBindingsMap(cm.Data)
	if err != nil {
		return fmt.Errorf("config export --routines: %w", err)
	}
	allRepos := slices.Sorted(maps.Keys(byRepo))
	var selected []string
	for _, repo := range allRepos {
		if *repoFilter != "" && !strings.EqualFold(repo, *repoFilter) {
			continue
		}
		if len(byRepo[repo]) == 0 {
			continue
		}
		selected = append(selected, repo)
	}
	if len(selected) == 0 {
		return nil
	}

	docs := make([][]byte, 0, len(selected))
	for _, repo := range selected {
		objName := resources.ObjectName(repo, allRepos)
		manifest, err := resources.RepositoryManifest(objName, targetNS, map[string]any{
			"repository": repo,
			"routines":   byRepo[repo],
		})
		if err != nil {
			return fmt.Errorf("config export --routines: %w", err)
		}
		docs = append(docs, bytes.TrimSpace(manifest))
	}
	_, err = fmt.Fprintf(r.Out, "%s\n", bytes.Join(docs, []byte("\n---\n")))
	return err
}
