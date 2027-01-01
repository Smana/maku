// SPDX-License-Identifier: Apache-2.0

// Package repofiles validates the factory configuration files a repository keeps on its default
// branch: the ownership fence (.github/maku.yaml), sandbox checks (.github/agent-checks.yaml),
// steering notes (.github/maku/steering/<class>.md), and upkeep routine prompts
// (.github/maku/upkeep/<name>.md), and the names three of them had before (repopath).
//
// The CLI (`maku repo lint`), the PR status check (`maku/config`), and default-branch fallback all
// call this package so one authority decides validity.
package repofiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/factory/steering"
	"github.com/Smana/maku/internal/factory/upkeep"
	"github.com/Smana/maku/internal/hardening"
)

// Code is the closed set of finding codes returned by Lint.
type Code string

// The closed finding codes.
const (
	CodeYAMLInvalid         Code = "yaml_invalid"
	CodeFenceInvalid        Code = "fence_invalid"
	CodeClassesRemoved      Code = "classes_removed"
	CodeMergePolicyInvalid  Code = "merge_policy_invalid"
	CodeHardeningInvalid    Code = "hardening_invalid"
	CodeCapabilitiesInvalid Code = "capabilities_invalid"
	CodeWorkflowInvalid     Code = "workflow_invalid"
	CodeReleasesInvalid     Code = "releases_invalid"
	CodeChecksInvalid       Code = "checks_invalid"
	CodeTestsInvalid        Code = "tests_invalid"
	CodeSteeringInvalid     Code = "steering_invalid"
	CodeUpkeepInvalid       Code = "upkeep_invalid"
	CodePathInvalid         Code = "path_invalid"
	CodeBothNames           Code = "both_names"
)

// Finding is one validation problem in a repository's factory files.
type Finding struct {
	Path    string `json:"path"`
	Line    int    `json:"line,omitempty"`
	Code    Code   `json:"code"`
	Message string `json:"message"`
}

// ChangeKind is the closed set of semantic changes reported by Diff.
type ChangeKind string

// The closed change kinds.
const (
	ChangeOwnershipGained   ChangeKind = "ownership_gained"
	ChangeOwnershipLost     ChangeKind = "ownership_lost"
	ChangeOwnershipMoved    ChangeKind = "ownership_moved"
	ChangeWorkflow          ChangeKind = "workflow_changed"
	ChangeReleases          ChangeKind = "releases_changed"
	ChangeCapabilityAdded   ChangeKind = "capability_added"
	ChangeCapabilityRemoved ChangeKind = "capability_removed"
	ChangeSteeringAdded     ChangeKind = "steering_added"
	ChangeSteeringRemoved   ChangeKind = "steering_removed"
	ChangeChecksStepAdded   ChangeKind = "checks_step_added"
	ChangeChecksStepRemoved ChangeKind = "checks_step_removed"
	ChangeDefinedByWidened  ChangeKind = "defined_by_widened"
	ChangeDefinedByNarrowed ChangeKind = "defined_by_narrowed"
)

// Change describes one semantic difference between base and head factory files.
type Change struct {
	Path    string     `json:"path"`
	Kind    ChangeKind `json:"kind"`
	Message string     `json:"message"`
}

// The directories of notes and prompts, under their current names.
const (
	steeringDir = repopath.Dir + "steering/"
	upkeepDir   = repopath.Dir + "upkeep/"
)

// current is files under their current names: a move from an old name is then no change at all. A
// file under both names is dropped, as the factory reads neither.
func current(files map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(files))
	for p, raw := range files {
		if _, both := files[repopath.Old(p)]; both && repopath.Old(p) != p {
			continue
		}
		if _, both := files[repopath.Current(p)]; both && repopath.Current(p) != p {
			continue
		}
		out[repopath.Current(p)] = raw
	}
	return out
}

// IsFactoryPath reports whether path (slash-separated, repository-relative) is a factory-managed
// repository file.
func IsFactoryPath(p string) bool {
	p = filepath.ToSlash(p)
	return p == ChecksPath || repopath.IsFile(p) ||
		strings.HasPrefix(repopath.Current(p), steeringDir) ||
		strings.HasPrefix(repopath.Current(p), upkeepDir)
}

// Lint validates every factory file in files. base is optional context (reserved for cross-revision
// checks; blast-radius reporting is Diff). Findings are returned sorted by path.
func Lint(files map[string][]byte, _ map[string][]byte) []Finding {
	paths := slices.Sorted(maps.Keys(files))
	var findings []Finding
	for _, p := range paths {
		raw := files[p]
		if _, both := files[repopath.Old(p)]; both && repopath.Old(p) != p {
			findings = append(findings, Finding{Path: p, Code: CodeBothNames, Message: repopath.Both(p).Error()})
		}
		switch cur := repopath.Current(p); {
		case repopath.IsFile(p):
			findings = append(findings, lintFence(p, raw)...)
		case p == ChecksPath:
			findings = append(findings, lintChecks(p, raw)...)
		case strings.HasPrefix(cur, steeringDir):
			findings = append(findings, lintSteering(p, raw)...)
		case strings.HasPrefix(cur, upkeepDir):
			findings = append(findings, lintUpkeep(p, raw)...)
		}
	}
	return findings
}

func lintFence(path string, raw []byte) []Finding {
	j, err := yaml.YAMLToJSONStrict(raw)
	if err != nil {
		return []Finding{{
			Path:    path,
			Line:    extractLine(err),
			Code:    CodeYAMLInvalid,
			Message: err.Error(),
		}}
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(j, &root); err != nil {
		return []Finding{{
			Path:    path,
			Code:    CodeFenceInvalid,
			Message: "fence: expected a YAML mapping",
		}}
	}

	var out []Finding
	if _, err := fence.Parse(raw); err != nil {
		out = append(out, Finding{
			Path:    path,
			Code:    CodeFenceInvalid,
			Message: err.Error(),
		})
	}

	if _, hasClasses := root["classes"]; hasClasses {
		out = append(out, Finding{
			Path:    path,
			Code:    CodeClassesRemoved,
			Message: mergepolicy.ErrClassesRemoved,
		})
	} else if _, hasMP := root["mergePolicies"]; hasMP {
		// mergepolicy.Parse refuses hardening at top level, so validate mergePolicies without it
		// while hardening is validated separately below.
		mpRaw := raw
		if _, hasHardening := root["hardening"]; hasHardening {
			stripped := make(map[string]json.RawMessage, len(root)-1)
			for k, v := range root {
				if k != "hardening" {
					stripped[k] = v
				}
			}
			if b, err := json.Marshal(stripped); err == nil {
				mpRaw = b
			}
		}
		if _, err := mergepolicy.Parse(mpRaw); err != nil {
			out = append(out, Finding{
				Path:    path,
				Code:    CodeMergePolicyInvalid,
				Message: err.Error(),
			})
		}
	}

	if hardRaw, hasHardening := root["hardening"]; hasHardening {
		if _, err := hardening.ParseRepositoryBlock(hardRaw, hardening.None); err != nil {
			out = append(out, Finding{
				Path:    path,
				Code:    CodeHardeningInvalid,
				Message: err.Error(),
			})
		}
	}

	if _, hasCaps := root["capabilities"]; hasCaps {
		if _, err := fence.CapabilityIDs(raw); err != nil {
			out = append(out, Finding{
				Path:    path,
				Code:    CodeCapabilitiesInvalid,
				Message: err.Error(),
			})
		}
	}

	if block, has := root["workflow"]; has {
		if _, err := config.ParseWorkflowChoice(block); err != nil {
			out = append(out, Finding{Path: path, Code: CodeWorkflowInvalid, Message: err.Error()})
		}
	}

	if value, has := root["releases"]; has {
		if _, err := config.ParseReleases(value); err != nil {
			out = append(out, Finding{Path: path, Code: CodeReleasesInvalid, Message: err.Error()})
		}
	}
	return out
}

func lintChecks(path string, raw []byte) []Finding {
	if _, err := ValidateChecks(raw); err != nil {
		code := CodeChecksInvalid
		switch {
		case isTestsError(err):
			code = CodeTestsInvalid
		case strings.Contains(err.Error(), ": not YAML:"):
			code = CodeYAMLInvalid
		}
		return []Finding{{
			Path:    path,
			Line:    extractLine(err),
			Code:    code,
			Message: err.Error(),
		}}
	}
	return nil
}

func lintSteering(path string, raw []byte) []Finding {
	rel := strings.TrimPrefix(repopath.Current(path), steeringDir)
	name, ok := strings.CutSuffix(rel, ".md")
	if !ok || strings.Contains(name, "/") || steering.Path(name) != repopath.Current(path) {
		return []Finding{{
			Path:    path,
			Code:    CodePathInvalid,
			Message: fmt.Sprintf("steering: filename %q must be <class>.md with [a-z0-9-]+", rel),
		}}
	}
	if err := steering.Validate(string(raw)); err != nil {
		return []Finding{{
			Path:    path,
			Line:    extractLine(err),
			Code:    CodeSteeringInvalid,
			Message: err.Error(),
		}}
	}
	return nil
}

func lintUpkeep(path string, raw []byte) []Finding {
	rel := strings.TrimPrefix(repopath.Current(path), upkeepDir)
	name, ok := strings.CutSuffix(rel, ".md")
	if !ok || strings.Contains(name, "/") || upkeep.PromptPath(name) != repopath.Current(path) {
		return []Finding{{
			Path:    path,
			Code:    CodePathInvalid,
			Message: fmt.Sprintf("upkeep: filename %q must be <routine>.md with a valid routine name", rel),
		}}
	}
	if err := upkeep.ValidatePrompt(string(raw)); err != nil {
		return []Finding{{
			Path:    path,
			Line:    extractLine(err),
			Code:    CodeUpkeepInvalid,
			Message: err.Error(),
		}}
	}
	return nil
}

// Diff summarizes semantic changes between base and head factory files: ownership transitions,
// steering notes added or removed, checks steps added or removed, and definedBy changes. A file
// that only moved from its old name to its current one is no change.
func Diff(base, head map[string][]byte) []Change {
	base, head = current(base), current(head)
	var changes []Change
	changes = append(changes, diffFence(base[repopath.File], head[repopath.File])...)
	changes = append(changes, diffSteering(base, head)...)
	changes = append(changes, diffChecks(base[ChecksPath], head[ChecksPath])...)
	return changes
}

func diffFence(baseRaw, headRaw []byte) []Change {
	var out []Change
	var baseOwner, headOwner string
	if len(baseRaw) > 0 {
		baseOwner, _ = fence.Parse(baseRaw)
	}
	if len(headRaw) > 0 {
		headOwner, _ = fence.Parse(headRaw)
	}
	switch {
	case baseOwner == "" && headOwner != "":
		out = append(out, Change{
			Path:    repopath.File,
			Kind:    ChangeOwnershipGained,
			Message: fmt.Sprintf("ownership gained by factory %q", headOwner),
		})
	case baseOwner != "" && headOwner == "":
		out = append(out, Change{
			Path:    repopath.File,
			Kind:    ChangeOwnershipLost,
			Message: fmt.Sprintf("ownership lost from factory %q", baseOwner),
		})
	case baseOwner != "" && headOwner != "" && baseOwner != headOwner:
		out = append(out, Change{
			Path:    repopath.File,
			Kind:    ChangeOwnershipMoved,
			Message: fmt.Sprintf("ownership moved from %q to %q", baseOwner, headOwner),
		})
	}
	if ch := releasesChange(baseRaw, headRaw); ch != "" {
		out = append(out, Change{Path: repopath.File, Kind: ChangeReleases, Message: ch})
	}
	var baseCaps, headCaps []string
	if len(baseRaw) > 0 {
		baseCaps, _ = fence.CapabilityIDs(baseRaw)
	}
	if len(headRaw) > 0 {
		headCaps, _ = fence.CapabilityIDs(headRaw)
	}
	baseSet := make(map[string]bool, len(baseCaps))
	for _, id := range baseCaps {
		baseSet[id] = true
	}
	headSet := make(map[string]bool, len(headCaps))
	for _, id := range headCaps {
		headSet[id] = true
	}
	for _, id := range headCaps {
		if !baseSet[id] {
			out = append(out, Change{
				Path:    repopath.File,
				Kind:    ChangeCapabilityAdded,
				Message: fmt.Sprintf("capability %q added", id),
			})
		}
	}
	for _, id := range baseCaps {
		if !headSet[id] {
			out = append(out, Change{
				Path:    repopath.File,
				Kind:    ChangeCapabilityRemoved,
				Message: fmt.Sprintf("capability %q removed", id),
			})
		}
	}
	return out
}

// releasesChange says what head changes in the versions the repository publishes: "" for nothing. A pattern with a
// fault is Lint's to name.
func releasesChange(baseRaw, headRaw []byte) string {
	was, _ := config.ReadReleases(baseRaw)
	now, err := config.ReadReleases(headRaw)
	switch {
	case err != nil || now == was:
		return ""
	case now == "":
		return "publishes no releases any more"
	case was == "":
		return fmt.Sprintf("publishes releases: the tags that match %q", now)
	default:
		return fmt.Sprintf("publishes releases: the tags that match %q, no longer %q", now, was)
	}
}

func diffSteering(base, head map[string][]byte) []Change {
	baseClasses := steeringClasses(base)
	headClasses := steeringClasses(head)
	var out []Change
	for _, c := range slices.Sorted(maps.Keys(headClasses)) {
		if !baseClasses[c] {
			out = append(out, Change{
				Path:    steeringDir + c + ".md",
				Kind:    ChangeSteeringAdded,
				Message: fmt.Sprintf("steering class %q added", c),
			})
		}
	}
	for _, c := range slices.Sorted(maps.Keys(baseClasses)) {
		if !headClasses[c] {
			out = append(out, Change{
				Path:    steeringDir + c + ".md",
				Kind:    ChangeSteeringRemoved,
				Message: fmt.Sprintf("steering class %q removed", c),
			})
		}
	}
	return out
}

func steeringClasses(files map[string][]byte) map[string]bool {
	out := map[string]bool{}
	for p := range files {
		if !strings.HasPrefix(p, steeringDir) {
			continue
		}
		rel := strings.TrimPrefix(p, steeringDir)
		if name, ok := strings.CutSuffix(rel, ".md"); ok && steering.Path(name) == p {
			out[name] = true
		}
	}
	return out
}

func diffChecks(baseRaw, headRaw []byte) []Change {
	var baseDecl, headDecl *ChecksDeclaration
	if len(baseRaw) > 0 {
		baseDecl, _ = ValidateChecks(baseRaw)
	}
	if len(headRaw) > 0 {
		headDecl, _ = ValidateChecks(headRaw)
	}
	if baseDecl == nil || headDecl == nil {
		return nil
	}

	var out []Change
	baseSteps := map[string]bool{}
	for _, s := range baseDecl.Steps {
		baseSteps[s.Name] = true
	}
	headSteps := map[string]bool{}
	for _, s := range headDecl.Steps {
		headSteps[s.Name] = true
	}
	for _, s := range baseDecl.Steps {
		if !headSteps[s.Name] {
			out = append(out, Change{
				Path:    ChecksPath,
				Kind:    ChangeChecksStepRemoved,
				Message: fmt.Sprintf("checks step %q removed", s.Name),
			})
		}
	}
	for _, s := range headDecl.Steps {
		if !baseSteps[s.Name] {
			out = append(out, Change{
				Path:    ChecksPath,
				Kind:    ChangeChecksStepAdded,
				Message: fmt.Sprintf("checks step %q added", s.Name),
			})
		}
	}

	baseDef := map[string]bool{}
	for _, d := range baseDecl.DefinedBy {
		baseDef[d] = true
	}
	headDef := map[string]bool{}
	for _, d := range headDecl.DefinedBy {
		headDef[d] = true
	}
	var added, removed []string
	for _, d := range headDecl.DefinedBy {
		if !baseDef[d] {
			added = append(added, d)
		}
	}
	for _, d := range baseDecl.DefinedBy {
		if !headDef[d] {
			removed = append(removed, d)
		}
	}
	slices.Sort(added)
	slices.Sort(removed)
	if len(added) > 0 {
		out = append(out, Change{
			Path:    ChecksPath,
			Kind:    ChangeDefinedByWidened,
			Message: fmt.Sprintf("definedBy widened with %s", strings.Join(added, ", ")),
		})
	}
	if len(removed) > 0 {
		out = append(out, Change{
			Path:    ChecksPath,
			Kind:    ChangeDefinedByNarrowed,
			Message: fmt.Sprintf("definedBy narrowed by removing %s", strings.Join(removed, ", ")),
		})
	}
	return out
}

// CollectDir reads all factory configuration files present under dir into a map keyed by
// slash-separated repository-relative paths. Missing files or directories are omitted.
func CollectDir(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, p := range []string{repopath.File, repopath.OldFile, ChecksPath} {
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p))) //nolint:gosec // repository checkout dir chosen by caller
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		files[p] = raw
	}
	for _, sub := range []string{steeringDir, upkeepDir, repopath.Old(steeringDir), repopath.Old(upkeepDir)} {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(sub)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", sub, err)
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			rel := sub + e.Name()
			raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))) //nolint:gosec // repository checkout dir chosen by caller
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", rel, err)
			}
			files[rel] = raw
		}
	}
	return files, nil
}

var lineRE = regexp.MustCompile(`\bline (\d+)\b`)

func extractLine(err error) int {
	if err == nil {
		return 0
	}
	m := lineRE.FindStringSubmatch(err.Error())
	if len(m) != 2 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}
