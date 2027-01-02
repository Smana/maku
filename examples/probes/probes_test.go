// SPDX-License-Identifier: Apache-2.0

// Package probes_test holds the CI findings probe workflows in examples/probes/ to Maku's
// actions-findings security and artifact contract (internal/factory/upkeep/findings.go).
package probes_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/robfig/cron/v3"
	"go.yaml.in/yaml/v3"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/upkeep"
)

var (
	expectedWorkflows = []string{
		"ci-audit.yaml",
		"codegen-drift.yaml",
		"coverage-gaps.yaml",
		"deadcode-go.yaml",
		"flaky-tests-junit.yaml",
		"vuln-triage.yaml",
	}

	pinnedUsesRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)*@[0-9a-f]{40}$`)

	allowedPermissionScopes = []string{
		"actions",
		"attestations",
		"checks",
		"contents",
		"deployments",
		"discussions",
		"id-token",
		"issues",
		"models",
		"packages",
		"pages",
		"pull-requests",
		"repository-projects",
		"security-events",
		"statuses",
		"workflows",
	}
)

type workflowFile struct {
	Name        string                 `yaml:"name"`
	RunName     string                 `yaml:"run-name"`
	On          map[string]any         `yaml:"on"`
	Permissions map[string]string      `yaml:"permissions"`
	Env         map[string]any         `yaml:"env"`
	Defaults    map[string]any         `yaml:"defaults"`
	Concurrency any                    `yaml:"concurrency"`
	Jobs        map[string]workflowJob `yaml:"jobs"`
}

type workflowJob struct {
	Name            string            `yaml:"name"`
	RunsOn          any               `yaml:"runs-on"`
	TimeoutMinutes  *int              `yaml:"timeout-minutes"`
	Permissions     map[string]string `yaml:"permissions"`
	Needs           any               `yaml:"needs"`
	If              string            `yaml:"if"`
	Env             map[string]any    `yaml:"env"`
	Defaults        map[string]any    `yaml:"defaults"`
	Concurrency     any               `yaml:"concurrency"`
	Strategy        map[string]any    `yaml:"strategy"`
	Outputs         map[string]string `yaml:"outputs"`
	ContinueOnError any               `yaml:"continue-on-error"`
	Container       any               `yaml:"container"`
	Services        map[string]any    `yaml:"services"`
	Environment     any               `yaml:"environment"`
	Uses            string            `yaml:"uses"`
	With            map[string]any    `yaml:"with"`
	Secrets         any               `yaml:"secrets"`
	Steps           []workflowStep    `yaml:"steps"`
}

type workflowStep struct {
	ID               string         `yaml:"id"`
	If               string         `yaml:"if"`
	Name             string         `yaml:"name"`
	Uses             string         `yaml:"uses"`
	Run              string         `yaml:"run"`
	Shell            string         `yaml:"shell"`
	With             map[string]any `yaml:"with"`
	Env              map[string]any `yaml:"env"`
	ContinueOnError  any            `yaml:"continue-on-error"`
	TimeoutMinutes   *int           `yaml:"timeout-minutes"`
	WorkingDirectory string         `yaml:"working-directory"`
}

type scheduleEntry struct {
	Cron string `yaml:"cron"`
}

func TestProbeWorkflows(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read examples/probes directory: %v", err)
	}

	var discovered []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if filepath.Ext(name) == ".yml" {
			t.Errorf("workflow %q uses .yml extension; probe examples must use .yaml", name)
			continue
		}
		if filepath.Ext(name) == ".yaml" {
			discovered = append(discovered, name)
		}
	}
	slices.Sort(discovered)

	for _, want := range expectedWorkflows {
		if !slices.Contains(discovered, want) {
			t.Errorf("missing expected probe workflow %q (discovered: %v)", want, discovered)
		}
	}

	for _, file := range discovered {
		t.Run(file, func(t *testing.T) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("read %s: %v", file, err)
			}
			if err := validateWorkflowYAML(raw); err != nil {
				t.Fatalf("%s failed probe contract validation: %v", file, err)
			}
		})
	}
}

func validateWorkflowYAML(raw []byte) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("empty workflow file")
	}

	nodeDec := yaml.NewDecoder(bytes.NewReader(raw))
	var root yaml.Node
	if err := nodeDec.Decode(&root); err != nil {
		return fmt.Errorf("parse YAML document: %w", err)
	}
	var extraDoc yaml.Node
	if err := nodeDec.Decode(&extraDoc); !errors.Is(err, io.EOF) {
		return errors.New("workflow must contain a single YAML document")
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return errors.New("workflow root must be a YAML mapping")
	}
	if err := checkNoDuplicateKeys(&root); err != nil {
		return err
	}

	docMap := root.Content[0]
	topPermNode, hasTopPerms := lookupMappingValue(docMap, "permissions")
	if !hasTopPerms {
		return errors.New("top-level permissions block is required")
	}
	if err := validatePermissionsNode("top-level permissions", topPermNode); err != nil {
		return err
	}

	onNode, hasOn := lookupMappingValue(docMap, "on")
	if !hasOn {
		return errors.New("top-level on block is required")
	}
	if err := validateTriggersNode(onNode); err != nil {
		return err
	}

	jobsNode, hasJobs := lookupMappingValue(docMap, "jobs")
	if !hasJobs || jobsNode.Kind != yaml.MappingNode || len(jobsNode.Content) == 0 {
		return errors.New("jobs must be a non-empty mapping")
	}
	for i := 0; i < len(jobsNode.Content); i += 2 {
		jobID := jobsNode.Content[i].Value
		jobMap := jobsNode.Content[i+1]
		if jobMap.Kind != yaml.MappingNode {
			return fmt.Errorf("job %q must be a mapping", jobID)
		}
		if jobPermNode, ok := lookupMappingValue(jobMap, "permissions"); ok {
			if err := validatePermissionsNode(fmt.Sprintf("job %q permissions", jobID), jobPermNode); err != nil {
				return err
			}
		}
	}

	strictDec := yaml.NewDecoder(bytes.NewReader(raw))
	strictDec.KnownFields(true)
	var wf workflowFile
	if err := strictDec.Decode(&wf); err != nil {
		return fmt.Errorf("strict schema decode: %w", err)
	}

	if len(wf.Jobs) == 0 {
		return errors.New("workflow defines no jobs")
	}

	uploadedFindings := false
	for jobID, job := range wf.Jobs {
		if job.TimeoutMinutes == nil {
			return fmt.Errorf("job %q must set timeout-minutes", jobID)
		}
		if *job.TimeoutMinutes <= 0 || *job.TimeoutMinutes > 60 {
			return fmt.Errorf("job %q timeout-minutes=%d must be in 1..60", jobID, *job.TimeoutMinutes)
		}
		if job.Uses != "" && !pinnedUsesRE.MatchString(job.Uses) {
			return fmt.Errorf("job %q uses %q must be pinned to a 40-char lowercase hex commit SHA", jobID, job.Uses)
		}
		if job.Uses == "" && len(job.Steps) == 0 {
			return fmt.Errorf("job %q defines no steps", jobID)
		}
		for idx, step := range job.Steps {
			if (step.Uses == "") == (step.Run == "") {
				return fmt.Errorf("job %q step %d must set either uses or run (not both or neither)", jobID, idx+1)
			}
			if step.Uses != "" && !pinnedUsesRE.MatchString(step.Uses) {
				return fmt.Errorf("job %q step %d uses %q must be pinned to a 40-char lowercase hex commit SHA", jobID, idx+1, step.Uses)
			}
			if step.TimeoutMinutes != nil && (*step.TimeoutMinutes <= 0 || *step.TimeoutMinutes > 60) {
				return fmt.Errorf("job %q step %d timeout-minutes=%d must be in 1..60", jobID, idx+1, *step.TimeoutMinutes)
			}
			if uploadsFindingsArtifact(step) {
				uploadedFindings = true
			}
		}
	}

	if !uploadedFindings {
		return fmt.Errorf(
			"workflow must upload artifact %q containing %q via actions/upload-artifact",
			config.DefaultProbeArtifact,
			config.DefaultProbeFile,
		)
	}
	return nil
}

func checkNoDuplicateKeys(n *yaml.Node) error {
	if n.Kind == yaml.MappingNode {
		seen := make(map[string]int, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if prevLine, dup := seen[k.Value]; dup {
				return fmt.Errorf("duplicate YAML key %q at line %d (first seen at line %d)", k.Value, k.Line, prevLine)
			}
			seen[k.Value] = k.Line
			if err := checkNoDuplicateKeys(n.Content[i+1]); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range n.Content {
		if err := checkNoDuplicateKeys(child); err != nil {
			return err
		}
	}
	return nil
}

func lookupMappingValue(m *yaml.Node, key string) (*yaml.Node, bool) {
	if m.Kind != yaml.MappingNode {
		return nil, false
	}
	for i := 0; i < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1], true
		}
	}
	return nil, false
}

func validatePermissionsNode(where string, n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("%s must be a mapping (never null, read-all, or write-all)", where)
	}
	for i := 0; i < len(n.Content); i += 2 {
		scope := n.Content[i].Value
		valNode := n.Content[i+1]
		if !slices.Contains(allowedPermissionScopes, scope) {
			return fmt.Errorf("%s declares unknown permission scope %q", where, scope)
		}
		if valNode.Kind != yaml.ScalarNode || valNode.Tag == "!!null" {
			return fmt.Errorf("%s scope %q must be a string scalar (\"read\" or \"none\")", where, scope)
		}
		switch valNode.Value {
		case "read", "none":
		case "write":
			return fmt.Errorf("%s scope %q grants forbidden write access", where, scope)
		default:
			return fmt.Errorf("%s scope %q has invalid level %q (want \"read\" or \"none\")", where, scope, valNode.Value)
		}
	}
	return nil
}

func validateTriggersNode(onNode *yaml.Node) error {
	if onNode.Kind != yaml.MappingNode {
		return errors.New("on must be a mapping declaring schedule and workflow_dispatch")
	}
	var hasSchedule, hasDispatch bool
	for i := 0; i < len(onNode.Content); i += 2 {
		trigger := onNode.Content[i].Value
		valNode := onNode.Content[i+1]
		switch trigger {
		case "schedule":
			hasSchedule = true
			rawSched, err := yaml.Marshal(valNode)
			if err != nil {
				return fmt.Errorf("marshal on.schedule: %w", err)
			}
			dec := yaml.NewDecoder(bytes.NewReader(rawSched))
			dec.KnownFields(true)
			var entries []scheduleEntry
			if err := dec.Decode(&entries); err != nil {
				return fmt.Errorf("on.schedule must be a list of {cron} entries: %w", err)
			}
			if len(entries) == 0 {
				return errors.New("on.schedule must contain at least one cron entry")
			}
			for idx, e := range entries {
				if strings.TrimSpace(e.Cron) == "" {
					return fmt.Errorf("on.schedule[%d].cron is empty", idx)
				}
				if _, err := cron.ParseStandard(e.Cron); err != nil {
					return fmt.Errorf("on.schedule[%d].cron %q is invalid: %w", idx, e.Cron, err)
				}
			}
		case "workflow_dispatch":
			hasDispatch = true
			isNullScalar := valNode.Kind == yaml.ScalarNode && valNode.Tag == "!!null"
			if valNode.Kind != yaml.MappingNode && !isNullScalar {
				return errors.New("on.workflow_dispatch must be empty or a mapping")
			}
		default:
			return fmt.Errorf("on.%s is not accepted by upkeep.DetectorRun (only schedule and workflow_dispatch)", trigger)
		}
	}
	if !hasSchedule {
		return errors.New("on.schedule is required")
	}
	if !hasDispatch {
		return errors.New("on.workflow_dispatch is required")
	}
	return nil
}

func uploadsFindingsArtifact(step workflowStep) bool {
	if !strings.HasPrefix(step.Uses, "actions/upload-artifact@") {
		return false
	}
	name, _ := step.With["name"].(string)
	if name != config.DefaultProbeArtifact {
		return false
	}
	rawPath, _ := step.With["path"].(string)
	var paths []string
	for line := range strings.SplitSeq(rawPath, "\n") {
		if p := strings.TrimSpace(line); p != "" {
			paths = append(paths, p)
		}
	}
	if len(paths) != 1 {
		return false
	}
	p := paths[0]
	return p == config.DefaultProbeFile || strings.HasSuffix(p, "/"+config.DefaultProbeFile)
}

func TestValidateWorkflowYAMLInvariants(t *testing.T) {
	const validBaseline = `
name: Baseline probe
on:
  schedule:
    - cron: "0 4 * * 1"
  workflow_dispatch:
permissions:
  contents: read
jobs:
  probe:
    runs-on: ubuntu-latest
    timeout-minutes: 15
    steps:
      - uses: actions/checkout@fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09
        with:
          persist-credentials: false
      - name: Emit empty findings
        run: printf '{"v":1,"items":[]}\n' > findings.json
      - uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9
        with:
          name: findings
          path: findings.json
`

	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name: "valid baseline workflow",
			yaml: validBaseline,
		},
		{
			name: "valid empty permissions map and runner temp findings path",
			yaml: strings.NewReplacer(
				"permissions:\n  contents: read", "permissions: {}",
				"path: findings.json", "path: ${{ runner.temp }}/findings.json",
			).Replace(validBaseline),
		},
		{
			name:    "missing top-level permissions",
			yaml:    strings.Replace(validBaseline, "permissions:\n  contents: read\n", "", 1),
			wantErr: "top-level permissions block is required",
		},
		{
			name:    "write-all top-level permissions",
			yaml:    strings.Replace(validBaseline, "permissions:\n  contents: read", "permissions: write-all", 1),
			wantErr: "top-level permissions must be a mapping",
		},
		{
			name:    "contents write rejected",
			yaml:    strings.Replace(validBaseline, "contents: read", "contents: write", 1),
			wantErr: `scope "contents" grants forbidden write access`,
		},
		{
			name:    "actions write rejected",
			yaml:    strings.Replace(validBaseline, "contents: read", "contents: read\n  actions: write", 1),
			wantErr: `scope "actions" grants forbidden write access`,
		},
		{
			name:    "issues write rejected",
			yaml:    strings.Replace(validBaseline, "contents: read", "issues: write", 1),
			wantErr: `scope "issues" grants forbidden write access`,
		},
		{
			name:    "pull-requests write rejected",
			yaml:    strings.Replace(validBaseline, "contents: read", "pull-requests: write", 1),
			wantErr: `scope "pull-requests" grants forbidden write access`,
		},
		{
			name:    "workflows write rejected",
			yaml:    strings.Replace(validBaseline, "contents: read", "workflows: write", 1),
			wantErr: `scope "workflows" grants forbidden write access`,
		},
		{
			name:    "id-token write rejected",
			yaml:    strings.Replace(validBaseline, "contents: read", "id-token: write", 1),
			wantErr: `scope "id-token" grants forbidden write access`,
		},
		{
			name:    "packages write rejected",
			yaml:    strings.Replace(validBaseline, "contents: read", "packages: write", 1),
			wantErr: `scope "packages" grants forbidden write access`,
		},
		{
			name: "job-level write escalation rejected",
			yaml: strings.Replace(
				validBaseline,
				"timeout-minutes: 15",
				"timeout-minutes: 15\n    permissions:\n      issues: write",
				1,
			),
			wantErr: `job "probe" permissions scope "issues" grants forbidden write access`,
		},
		{
			name:    "missing schedule trigger",
			yaml:    strings.Replace(validBaseline, "  schedule:\n    - cron: \"0 4 * * 1\"\n", "", 1),
			wantErr: "on.schedule is required",
		},
		{
			name:    "invalid cron expression",
			yaml:    strings.Replace(validBaseline, `0 4 * * 1`, `99 99 * * *`, 1),
			wantErr: "is invalid",
		},
		{
			name:    "missing workflow_dispatch trigger",
			yaml:    strings.Replace(validBaseline, "  workflow_dispatch:\n", "", 1),
			wantErr: "on.workflow_dispatch is required",
		},
		{
			name:    "disallowed pull_request_target trigger",
			yaml:    strings.Replace(validBaseline, "  workflow_dispatch:", "  workflow_dispatch:\n  pull_request_target:", 1),
			wantErr: "on.pull_request_target is not accepted",
		},
		{
			name:    "missing job timeout-minutes",
			yaml:    strings.Replace(validBaseline, "    timeout-minutes: 15\n", "", 1),
			wantErr: `job "probe" must set timeout-minutes`,
		},
		{
			name:    "zero job timeout-minutes",
			yaml:    strings.Replace(validBaseline, "timeout-minutes: 15", "timeout-minutes: 0", 1),
			wantErr: "timeout-minutes=0 must be in 1..60",
		},
		{
			name:    "over-cap job timeout-minutes",
			yaml:    strings.Replace(validBaseline, "timeout-minutes: 15", "timeout-minutes: 61", 1),
			wantErr: "timeout-minutes=61 must be in 1..60",
		},
		{
			name:    "mutable tag uses pin rejected",
			yaml:    strings.Replace(validBaseline, "actions/checkout@fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09", "actions/checkout@v5", 1),
			wantErr: "must be pinned to a 40-char lowercase hex commit SHA",
		},
		{
			name:    "uppercase hex SHA uses pin rejected",
			yaml:    strings.Replace(validBaseline, "fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09", "FBC6F3992D24B796D5A048FF273F7FCC4A7B6C09", 1),
			wantErr: "must be pinned to a 40-char lowercase hex commit SHA",
		},
		{
			name:    "short 39-hex SHA uses pin rejected",
			yaml:    strings.Replace(validBaseline, "fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09", "fbc6f3992d24b796d5a048ff273f7fcc4a7b6c0", 1),
			wantErr: "must be pinned to a 40-char lowercase hex commit SHA",
		},
		{
			name:    "wrong uploaded artifact name",
			yaml:    strings.Replace(validBaseline, "name: findings", "name: probe-report", 1),
			wantErr: `must upload artifact "findings" containing "findings.json"`,
		},
		{
			name:    "wrong uploaded file name",
			yaml:    strings.Replace(validBaseline, "path: findings.json", "path: results.json", 1),
			wantErr: `must upload artifact "findings" containing "findings.json"`,
		},
		{
			name:    "duplicate YAML key rejected",
			yaml:    validBaseline + "permissions: {}\n",
			wantErr: `duplicate YAML key "permissions"`,
		},
		{
			name:    "unknown workflow field rejected",
			yaml:    validBaseline + "unexpected-top-key: true\n",
			wantErr: "strict schema decode",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateWorkflowYAML([]byte(tc.yaml))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected validation error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got error %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestSampleFindingsPayloads(t *testing.T) {
	catalogProtected := []string{`^\.github/agent-factory/`, `^\.github/maku/`}

	samples := []struct {
		workflow    string
		maxFindings int
		wantItems   int
		wantIDs     []string
		raw         string
	}{
		{
			workflow:    "deadcode-go.yaml",
			maxFindings: 1,
			wantItems:   1,
			wantIDs:     []string{"deadcode:internal/cache/ttl.go:purgeExpiredLocked"},
			raw: `{
  "v": 1,
  "items": [
    {
      "id": "deadcode:internal/cache/ttl.go:purgeExpiredLocked",
      "file": "internal/cache/ttl.go",
      "line": 84,
      "symbol": "purgeExpiredLocked",
      "summary": "Unreachable function purgeExpiredLocked reported by golang.org/x/tools/cmd/deadcode.",
      "evidence": "internal/cache/ttl.go:84:6: unreachable func: purgeExpiredLocked",
      "fixHint": "Delete purgeExpiredLocked and any unreferenced helper types if not invoked via reflection or build tags."
    }
  ]
}`,
		},
		{
			workflow:    "flaky-tests-junit.yaml",
			maxFindings: 1,
			wantItems:   1,
			wantIDs:     []string{"flaky:internal/fanout/hub_test.go:TestHubCoalescesBurst"},
			raw: `{
  "v": 1,
  "items": [
    {
      "id": "flaky:internal/fanout/hub_test.go:TestHubCoalescesBurst",
      "file": "internal/fanout/hub_test.go",
      "line": 118,
      "symbol": "TestHubCoalescesBurst",
      "summary": "Test failed and passed across retries on the same commit (2 failures in 10 runs).",
      "evidence": "JUnit testcase classname=github.com/acme/app/internal/fanout name=TestHubCoalescesBurst retries=2/10",
      "fixHint": "Replace wall-clock sleep waits with deterministic channel synchronization or an injected clock."
    }
  ]
}`,
		},
		{
			workflow:    "coverage-gaps.yaml",
			maxFindings: 1,
			wantItems:   1,
			wantIDs:     []string{"cov:internal/redact/scan.go:RedactNestedSlice"},
			raw: `{
  "v": 1,
  "items": [
    {
      "id": "cov:internal/redact/scan.go:RedactNestedSlice",
      "file": "internal/redact/scan.go",
      "line": 63,
      "symbol": "RedactNestedSlice",
      "summary": "RedactNestedSlice in internal/redact/scan.go has 0.0% statement coverage (3 commits in the last 30 days).",
      "evidence": "go tool cover reported 0.0% statement coverage (below 50.0% threshold); git log counted 3 commits touching internal/redact/scan.go in the last 30 days.",
      "fixHint": "Add focused table-driven unit tests in internal/redact/scan_test.go exercising RedactNestedSlice branches and error paths."
    }
  ]
}`,
		},
		{
			workflow:    "ci-audit.yaml",
			maxFindings: 1,
			wantItems:   1,
			wantIDs:     []string{"ci:.github/workflows/ci.yaml:slow-uncached-job:test-integration"},
			raw: `{
  "v": 1,
  "items": [
    {
      "id": "ci:.github/workflows/ci.yaml:slow-uncached-job:test-integration",
      "file": ".github/workflows/ci.yaml",
      "line": 92,
      "symbol": "test-integration",
      "summary": "Job test-integration p95 duration is 14m20s across 12 main runs without dependency caching.",
      "evidence": "p50=11m40s p95=14m20s over 7 days on main (threshold 8m00s); no cache step detected",
      "fixHint": "Cache read-only toolchain and module downloads while preserving SHA-pinned actions, -race, and read-only permissions."
    }
  ]
}`,
		},
		{
			workflow:    "codegen-drift.yaml",
			maxFindings: 5,
			wantItems:   2,
			wantIDs: []string{
				"codegen:config/crd/maku.ogenki.io_routines.yaml",
				"codegen:api/factory/v1alpha1/zz_generated.deepcopy.go",
			},
			raw: `{
  "v": 1,
  "items": [
    {
      "id": "codegen:config/crd/maku.ogenki.io_routines.yaml",
      "file": "config/crd/maku.ogenki.io_routines.yaml",
      "summary": "Generated CRD manifest differs from api/factory/v1alpha1 Go types after running generator.",
      "evidence": "git diff --exit-code -- config/crd/maku.ogenki.io_routines.yaml exited 1 (+12 -4 lines)",
      "fixHint": "Run task crd:gen and commit the regenerated CRD manifest."
    },
    {
      "id": "codegen:api/factory/v1alpha1/zz_generated.deepcopy.go",
      "file": "api/factory/v1alpha1/zz_generated.deepcopy.go",
      "summary": "Generated DeepCopy methods are out of sync with RoutineSpec fields.",
      "evidence": "git diff --exit-code -- api/factory/v1alpha1/zz_generated.deepcopy.go exited 1 (+6 -0 lines)",
      "fixHint": "Run task crd:gen without hand-editing generated files."
    }
  ]
}`,
		},
		{
			workflow:    "vuln-triage.yaml",
			maxFindings: 1,
			wantItems:   1,
			wantIDs:     []string{"vuln:GO-2026-3104"},
			raw: `{
  "v": 1,
  "items": [
    {
      "id": "vuln:GO-2026-3104",
      "file": "internal/htmlparse/extract.go",
      "line": 34,
      "symbol": "internal/htmlparse.Extract",
      "summary": "Call-graph-reachable vulnerability GO-2026-3104 in golang.org/x/net v0.33.0, fixed in v0.36.0.",
      "evidence": "govulncheck -json: GO-2026-3104 reachable call stack internal/htmlparse.Extract -> golang.org/x/net/html.Parse",
      "fixHint": "Upgrade golang.org/x/net to v0.36.0 or newer and verify go mod tidy and govulncheck pass."
    }
  ]
}`,
		},
	}

	covered := make([]string, 0, len(samples))
	for _, tc := range samples {
		covered = append(covered, tc.workflow)
		t.Run(tc.workflow, func(t *testing.T) {
			doc, err := upkeep.ParseFindings([]byte(tc.raw))
			if err != nil {
				t.Fatalf("ParseFindings(%s): %v", tc.workflow, err)
			}
			if doc.V != 1 {
				t.Fatalf("got version %d, want 1", doc.V)
			}
			if len(doc.Items) != tc.wantItems {
				t.Fatalf("got %d items, want %d", len(doc.Items), tc.wantItems)
			}

			agreed := upkeep.AgreedFindings([][]upkeep.FindingItem{doc.Items, doc.Items})
			kept, drops := upkeep.FilterFindings(agreed, catalogProtected, nil, tc.maxFindings)
			if len(kept) != tc.wantItems || len(drops) != 0 {
				t.Fatalf("FilterFindings kept=%d drops=%v, want %d items with 0 drops", len(kept), drops, tc.wantItems)
			}

			rendered, gotIDs, left := upkeep.RenderFindingsText("Inspect reported findings.", kept, "a1b2c3d4", 0)
			if left != 0 || !slices.Equal(gotIDs, tc.wantIDs) {
				t.Fatalf("RenderFindingsText ids=%v left=%d, want ids=%v left=0", gotIDs, left, tc.wantIDs)
			}
			if !strings.Contains(rendered, "FINDINGS-DATA-a1b2c3d4") {
				t.Fatalf("rendered text missing FINDINGS-DATA fence:\n%s", rendered)
			}
		})
	}

	slices.Sort(covered)
	if !slices.Equal(covered, expectedWorkflows) {
		t.Fatalf("sample payloads cover %v, want %v", covered, expectedWorkflows)
	}

	t.Run("clean empty findings payload", func(t *testing.T) {
		doc, err := upkeep.ParseFindings([]byte(`{"v": 1, "items": []}`))
		if err != nil {
			t.Fatalf("ParseFindings empty items: %v", err)
		}
		if doc.V != 1 || len(doc.Items) != 0 {
			t.Fatalf("got %+v, want v=1 with 0 items", doc)
		}
	})

	t.Run("refuses malformed probe payloads", func(t *testing.T) {
		badPayloads := []struct {
			name string
			raw  string
		}{
			{
				name: "dot-slash relative file path",
				raw:  `{"v":1,"items":[{"id":"deadcode:a.go:Foo","file":"./a.go","summary":"Unused Foo."}]}`,
			},
			{
				name: "whitespace in finding id",
				raw:  `{"v":1,"items":[{"id":"flaky:Test Foo","file":"foo_test.go","summary":"Flaky test."}]}`,
			},
			{
				name: "unknown item field",
				raw:  `{"v":1,"items":[{"id":"vuln:GO-1","file":"go.mod","summary":"Vuln.","severity":"HIGH"}]}`,
			},
		}
		for _, bad := range badPayloads {
			t.Run(bad.name, func(t *testing.T) {
				if _, err := upkeep.ParseFindings([]byte(bad.raw)); !errors.Is(err, upkeep.ErrFindingsRefused) {
					t.Fatalf("got err=%v, want ErrFindingsRefused", err)
				}
			})
		}
	})
}
