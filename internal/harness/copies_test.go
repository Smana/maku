// SPDX-License-Identifier: Apache-2.0

package harness_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/harness"
)

const root = "../.."

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path)) //nolint:gosec // a repository file named by this test
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// same fails unless got holds exactly want, in any order.
func same(t *testing.T, got, want []string) {
	t.Helper()
	got, want = slices.Clone(got), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	if got = slices.Compact(got); !slices.Equal(got, want) {
		t.Errorf("this copy holds %v, internal/harness lists %v", got, want)
	}
}

// enums collects the enum of every property called harness or treatmentHarness under node.
func enums(node any, found *[][]string) {
	switch n := node.(type) {
	case map[string]any:
		for key, v := range n {
			if m, ok := v.(map[string]any); ok && (key == "harness" || key == "treatmentHarness") && m["type"] == "string" {
				var values []string
				list, _ := m["enum"].([]any)
				for _, e := range list {
					s, _ := e.(string)
					values = append(values, s)
				}
				*found = append(*found, values)
			}
			enums(v, found)
		}
	case []any:
		for _, v := range n {
			enums(v, found)
		}
	}
}

// The CRD markers, through the CRDs crd:gen writes (crd:check holds those to the markers).
func TestCRDEnums(t *testing.T) {
	for file, count := range map[string]int{"agentruns": 1, "factories": 2, "tasks": 3} {
		for _, dir := range []string{"config/crd", "charts/agent-factory-crds/files"} {
			path := dir + "/maku.ogenki.io_" + file + ".yaml"
			t.Run(path, func(t *testing.T) {
				var doc any
				if err := yaml.Unmarshal([]byte(read(t, path)), &doc); err != nil {
					t.Fatal(err)
				}
				var found [][]string
				enums(doc, &found)
				if len(found) != count {
					t.Fatalf("%d harness enums, want %d: update this test's count with the CRD", len(found), count)
				}
				for _, got := range found {
					same(t, got, harness.Names())
				}
			})
		}
	}
}

// harnessImages are the directories under images/ whose Dockerfile ships the harness entrypoint.
func harnessImages(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "images/*/Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		dir := filepath.Base(filepath.Dir(f))
		if strings.Contains(read(t, "images/"+dir+"/Dockerfile"), "agent_run.py") {
			out = append(out, dir)
		}
	}
	return out
}

func listed(field func(harness.Harness) string, keep func(harness.Harness) bool) []string {
	var out []string
	for _, h := range harness.All() {
		if keep(h) {
			out = append(out, field(h))
		}
	}
	return out
}

func name(h harness.Harness) string    { return h.Name }
func image(h harness.Harness) string   { return h.Image }
func key(h harness.Harness) string     { return h.ImageKey }
func every(harness.Harness) bool       { return true }
func released(h harness.Harness) bool  { return !h.Unreleased }
func published(h harness.Harness) bool { return h.OpenSource && !h.Unreleased }

// matches returns each file's first capture of re, kept when it is a harness image.
func matches(t *testing.T, text, re string, images []string) []string {
	t.Helper()
	var out []string
	for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(text, -1) {
		if slices.Contains(images, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

func TestImages(t *testing.T) {
	images := harnessImages(t)
	t.Run("images/*/Dockerfile", func(t *testing.T) { same(t, images, listed(image, every)) })
	for _, path := range []string{".github/workflows/ci.yaml", ".github/workflows/release.yaml"} {
		text := read(t, path)
		t.Run(path+" test stages", func(t *testing.T) {
			same(t, matches(t, text, `(?:file|context): images/(maku-[a-z]+)`, images), listed(image, every))
		})
		lists := regexp.MustCompile(`(?m)^\s+(?:image: \[)?(maku-broker,? .*maku-slack)\]?$`).FindAllStringSubmatch(text, -1)
		if len(lists) != 2 {
			t.Fatalf("%s: %d image lists, want 2: update this test with the workflow", path, len(lists))
		}
		for _, l := range lists {
			t.Run(path+" "+l[1][:20], func(t *testing.T) {
				same(t, matches(t, l[1], `(maku-[a-z-]+)`, images), listed(image, published))
			})
		}
	}
	t.Run("hack/ci-changes.sh", func(t *testing.T) {
		same(t, matches(t, read(t, "hack/ci-changes.sh"), `images/(maku-[a-z]+)/\*`, images), listed(image, every))
	})
	t.Run("taskfile.yaml", func(t *testing.T) {
		same(t, matches(t, read(t, "taskfile.yaml"), `docker build --target test (?:-f )?images/(maku-[a-z]+)`, images), listed(image, every))
	})
}

func TestChartImageKeys(t *testing.T) {
	images := harnessImages(t)
	var values struct {
		RunController struct {
			Images map[string]struct {
				Repository string `json:"repository"`
			} `json:"images"`
		} `json:"runController"`
	}
	if err := yaml.Unmarshal([]byte(read(t, "charts/maku-core/values.yaml")), &values); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k, v := range values.RunController.Images {
		if v.Repository == "" || slices.Contains(images, filepath.Base(v.Repository)) {
			keys = append(keys, k)
		}
	}
	t.Run("charts/maku-core/values.yaml", func(t *testing.T) { same(t, keys, listed(key, released)) })
	for _, path := range []string{"charts/maku-core/templates/run-controller-config.yaml", "charts/maku-core/templates/run-pod-policy.yaml"} {
		t.Run(path, func(t *testing.T) {
			var got []string
			for _, m := range regexp.MustCompile(`\$c\.images\.([a-zA-Z]+)`).FindAllStringSubmatch(read(t, path), -1) {
				if slices.Contains(keys, m[1]) {
					got = append(got, m[1])
				}
			}
			same(t, got, listed(key, released))
		})
	}
}

// The umbrella refuses a harness whose image is not set, so it holds each harness's image key.
func TestUmbrellaImageKeys(t *testing.T) {
	m := regexp.MustCompile(`(?s)define "afumbrella.harnesses" -}}\n\{\{- \$keys := dict (.*?) -}}`).FindStringSubmatch(read(t, "charts/agent-factory/templates/_helpers.tpl"))
	if m == nil {
		t.Fatal("afumbrella.harnesses has no $keys dict on its first line")
	}
	var got, want []string
	for _, pair := range regexp.MustCompile(`"([^"]+)" "([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
		got = append(got, pair[1]+"="+pair[2])
	}
	for _, h := range harness.All() {
		if released(h) {
			want = append(want, h.Name+"="+h.ImageKey)
		}
	}
	same(t, got, want)
}

func TestPythonDriverSelection(t *testing.T) {
	body := read(t, "images/maku-harness/agent_run.py")
	_, body, ok := strings.Cut(body, "def driver_for(")
	if !ok {
		t.Fatal("agent_run.py has no driver_for: find where AGENT_HARNESS is read now")
	}
	body, _, _ = strings.Cut(body, "raise ValueError('unsupported AGENT_HARNESS")
	var got []string
	for _, m := range regexp.MustCompile(`kind (?:==|in) (?:\("", )?"([a-z-]+)"`).FindAllStringSubmatch(body, -1) {
		got = append(got, m[1])
	}
	same(t, got, listed(name, every))
}

func TestDashboardNamesEveryHarness(t *testing.T) {
	if want := "harness label (" + harness.OneOf() + ")"; !strings.Contains(read(t, "charts/agent-factory/files/dashboards/agent-factory.json"), want) {
		t.Errorf("the cost panel's description does not say %q", want)
	}
}
