// SPDX-License-Identifier: Apache-2.0

package repofiles

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"
)

const (
	// ChecksPath is the repository's sandbox checks declaration.
	ChecksPath = ".github/agent-checks.yaml"

	defaultChecksMinutes = 8
	defaultTestsMinutes  = 5
	maxChecksMinutes     = 15
	maxChecksSteps       = 32
)

var stepNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ChecksDeclaration is a validated .github/agent-checks.yaml declaration.
type ChecksDeclaration struct {
	Minutes   int
	Tools     []string
	DefinedBy []string
	Steps     []CheckStep
	HasTests  bool
}

// CheckStep is one step in .github/agent-checks.yaml.
type CheckStep struct {
	Name           string
	Run            string
	CI             string
	TimeoutMinutes int
	StopOnFailure  bool
	Paths          []string
}

// errTestsSection tags errors coming from the optional tests section so Lint can classify them.
type errTestsSection struct{ err error }

func (e errTestsSection) Error() string { return e.err.Error() }
func (e errTestsSection) Unwrap() error { return e.err }

// ValidateChecks parses and validates .github/agent-checks.yaml using the same rules as
// images/maku-harness/agent_checks.py:validate (and test_contract.py:validate when tests is set).
func ValidateChecks(raw []byte) (*ChecksDeclaration, error) {
	j, err := yaml.YAMLToJSONStrict(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: not YAML: %w", ChecksPath, err)
	}
	dec := json.NewDecoder(bytes.NewReader(j))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("%s: %w", ChecksPath, err)
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: not a mapping", ChecksPath)
	}

	allowedTop := map[string]bool{
		"version": true, "timeoutMinutes": true, "tools": true,
		"definedBy": true, "steps": true, "ciOnly": true, "tests": true,
	}
	if extra := extraKeys(root, allowedTop); len(extra) > 0 {
		return nil, fmt.Errorf("%s: unknown keys %v", ChecksPath, extra)
	}

	v, ok := exactInt(root["version"])
	if !ok || v != 1 {
		return nil, fmt.Errorf("%s: version must be 1", ChecksPath)
	}

	minutes := defaultChecksMinutes
	if rawMin, exists := root["timeoutMinutes"]; exists {
		m, ok := exactInt(rawMin)
		if !ok || m < 1 || m > maxChecksMinutes {
			return nil, fmt.Errorf("%s: timeoutMinutes must be 1 to %d", ChecksPath, maxChecksMinutes)
		}
		minutes = m
	}

	tools, err := nonEmptyStringList(root, "tools")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ChecksPath, err)
	}
	definedBy, err := nonEmptyStringList(root, "definedBy")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ChecksPath, err)
	}

	stepsRaw, ok := root["steps"].([]any)
	if !ok || len(stepsRaw) < 1 || len(stepsRaw) > maxChecksSteps {
		return nil, fmt.Errorf("%s: steps must be a list of 1 to %d items", ChecksPath, maxChecksSteps)
	}

	allowedStep := map[string]bool{
		"name": true, "run": true, "ci": true,
		"timeoutMinutes": true, "stopOnFailure": true, "paths": true,
	}
	seenNames := make(map[string]bool, len(stepsRaw))
	steps := make([]CheckStep, 0, len(stepsRaw))
	for _, item := range stepsRaw {
		sm, ok := item.(map[string]any)
		if !ok || len(extraKeys(sm, allowedStep)) > 0 {
			return nil, fmt.Errorf("%s: a step takes name, run, ci, timeoutMinutes, stopOnFailure and paths", ChecksPath)
		}
		name, ok := sm["name"].(string)
		if !ok || !stepNameRE.MatchString(name) || seenNames[name] {
			return nil, fmt.Errorf("%s: step names are unique and match %s", ChecksPath, stepNameRE.String())
		}
		seenNames[name] = true

		run, ok := sm["run"].(string)
		if !ok || strings.TrimSpace(run) == "" {
			return nil, fmt.Errorf("%s: step %s has no run", ChecksPath, name)
		}
		ci, ok := sm["ci"].(string)
		if !ok || ci == "" {
			return nil, fmt.Errorf("%s: step %s names no ci check", ChecksPath, name)
		}

		t := minutes
		if rawT, exists := sm["timeoutMinutes"]; exists {
			tv, ok := exactInt(rawT)
			if !ok || tv < 1 || tv > minutes {
				return nil, fmt.Errorf("%s: step %s: timeoutMinutes must be 1 to %d", ChecksPath, name, minutes)
			}
			t = tv
		}

		stopOnFailure := false
		if rawStop, exists := sm["stopOnFailure"]; exists {
			b, ok := rawStop.(bool)
			if !ok {
				return nil, fmt.Errorf("%s: step %s: stopOnFailure is a boolean", ChecksPath, name)
			}
			stopOnFailure = b
		}

		var paths []string
		if rawPaths, exists := sm["paths"]; exists {
			ps, ok := rawPaths.([]any)
			if !ok {
				return nil, fmt.Errorf("%s: step %s: paths must be a list of non-empty regexes", ChecksPath, name)
			}
			paths = make([]string, 0, len(ps))
			for _, p := range ps {
				pat, ok := p.(string)
				if !ok || pat == "" {
					return nil, fmt.Errorf("%s: step %s: paths must be a list of non-empty regexes", ChecksPath, name)
				}
				if _, err := regexp.Compile(pat); err != nil {
					return nil, fmt.Errorf("%s: step %s: invalid paths regex %q: %w", ChecksPath, name, pat, err)
				}
				paths = append(paths, pat)
			}
		}

		steps = append(steps, CheckStep{
			Name:           name,
			Run:            run,
			CI:             ci,
			TimeoutMinutes: t,
			StopOnFailure:  stopOnFailure,
			Paths:          paths,
		})
	}

	if rawCIOnly, exists := root["ciOnly"]; exists {
		list, ok := rawCIOnly.([]any)
		if !ok {
			return nil, fmt.Errorf("%s: every ciOnly entry has exactly check, part and why", ChecksPath)
		}
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok || len(m) != 3 {
				return nil, fmt.Errorf("%s: every ciOnly entry has exactly check, part and why", ChecksPath)
			}
			for _, k := range []string{"check", "part", "why"} {
				if _, ok := m[k].(string); !ok {
					return nil, fmt.Errorf("%s: every ciOnly entry has exactly check, part and why", ChecksPath)
				}
			}
		}
	}

	hasTests := false
	if rawTests, exists := root["tests"]; exists {
		hasTests = true
		if err := validateTestsSection(rawTests); err != nil {
			return nil, errTestsSection{err: err}
		}
	}

	return &ChecksDeclaration{
		Minutes:   minutes,
		Tools:     tools,
		DefinedBy: definedBy,
		Steps:     steps,
		HasTests:  hasTests,
	}, nil
}

func validateTestsSection(raw any) error {
	t, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("%s: tests: must be a mapping", ChecksPath)
	}
	allowed := map[string]bool{
		"paths": true, "select": true, "runner": true, "run": true, "timeoutMinutes": true,
	}
	if extra := extraKeys(t, allowed); len(extra) > 0 {
		return fmt.Errorf("%s: tests: unknown keys %v", ChecksPath, extra)
	}
	for _, key := range []string{"paths", "select", "runner"} {
		list, ok := t[key].([]any)
		if !ok || len(list) == 0 {
			return fmt.Errorf("%s: tests: %s must be a non-empty list of relative paths", ChecksPath, key)
		}
		for _, item := range list {
			s, ok := item.(string)
			if !ok || s == "" || strings.HasPrefix(s, "/") {
				return fmt.Errorf("%s: tests: %s must be a non-empty list of relative paths", ChecksPath, key)
			}
		}
	}
	run, ok := t["run"].(string)
	if !ok || strings.TrimSpace(run) == "" {
		return fmt.Errorf("%s: tests: no run", ChecksPath)
	}
	if rawMin, exists := t["timeoutMinutes"]; exists {
		m, ok := exactInt(rawMin)
		if !ok || m < 1 || m > maxChecksMinutes {
			return fmt.Errorf("%s: tests: timeoutMinutes must be 1 to %d", ChecksPath, maxChecksMinutes)
		}
	}
	return nil
}

func extraKeys(m map[string]any, allowed map[string]bool) []string {
	var extra []string
	for k := range m {
		if !allowed[k] {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	return extra
}

func exactInt(v any) (int, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	s := n.String()
	if strings.ContainsAny(s, ".eE") {
		return 0, false
	}
	i, err := strconv.Atoi(s)
	return i, err == nil
}

func nonEmptyStringList(root map[string]any, key string) ([]string, error) {
	raw, exists := root[key]
	if !exists {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a list of strings", key)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok || s == "" {
			return nil, fmt.Errorf("%s must be a list of strings", key)
		}
		out = append(out, s)
	}
	return out, nil
}

func isTestsError(err error) bool {
	var te errTestsSection
	return errors.As(err, &te)
}
