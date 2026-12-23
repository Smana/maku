// SPDX-License-Identifier: Apache-2.0

package app

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	docPath   = regexp.MustCompile(`\bdocs/[\w./-]+\.md\b`)
	siteLink  = regexp.MustCompile(`https://maku\.build/docs/([\w/-]*)(?:#([\w-]+))?`)
	chartText = regexp.MustCompile(`/charts/[^/]+/(templates|files)/`)
	heading   = regexp.MustCompile(`(?m)^#+ +(.*?)(?: *\{#([\w-]+)\})?$`)
	notSlug   = regexp.MustCompile(`[^\w\s-]`)
)

// Every documentation page a binary's text names exists: a site link's page and anchor, or a file of
// this repository. The pages moved to the site once, and the messages kept the old paths.
func TestPrintedDocLinksOpen(t *testing.T) {
	const root = "../.."
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				text, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatalf("%s: %v", p, err)
				}
				docLinksOpen(t, root, p, text)
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// The same for what a chart prints: the messages of its templates, its alerts and its values schema.
func TestChartDocLinksOpen(t *testing.T) {
	const root = "../.."
	files, err := filepath.Glob(filepath.Join(root, "charts/*/values.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(filepath.Join(root, "charts"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && chartText.MatchString(filepath.ToSlash(p)) {
			files = append(files, p)
		}
		return err
	})
	if err != nil || len(files) < 20 {
		t.Fatalf("%d chart files, %v", len(files), err)
	}
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		docLinksOpen(t, root, p, strings.ReplaceAll(string(raw), "__DOCS__", "https://maku.build/docs")) // the alerts' docsURL
	}
}

// docLinksOpen fails t for each documentation page that text, of file p, names and that does not exist.
func docLinksOpen(t *testing.T, root, p, text string) {
	t.Helper()
	elsewhere := map[string]bool{"docs/drill/injection.md": true} // a file of the repository a drill runs on
	for _, m := range siteLink.FindAllStringSubmatch(text, -1) {
		if !sitePageHas(t, root, m[1], m[2]) {
			t.Errorf("%s: %s opens nothing", p, m[0])
		}
	}
	for _, doc := range docPath.FindAllString(siteLink.ReplaceAllString(text, ""), -1) {
		if _, err := os.Stat(filepath.Join(root, doc)); err != nil && !elsewhere[doc] {
			t.Errorf("%s: %s does not exist", p, doc)
		}
	}
}

// sitePageHas is whether the site has page, and anchor on it unless "".
func sitePageHas(t *testing.T, root, page, anchor string) bool {
	t.Helper()
	base := filepath.Join(root, "website/content/docs", page)
	raw, err := os.ReadFile(base + ".md")
	if errors.Is(err, fs.ErrNotExist) {
		raw, err = os.ReadFile(filepath.Join(base, "_index.md"))
	}
	if err != nil {
		return false
	}
	if anchor == "" || strings.Contains(string(raw), `id="`+anchor+`"`) {
		return true
	}
	for _, h := range heading.FindAllStringSubmatch(string(raw), -1) {
		slug := h[2]
		if slug == "" {
			slug = strings.ReplaceAll(notSlug.ReplaceAllString(strings.ToLower(h[1]), ""), " ", "-")
		}
		if slug == anchor {
			return true
		}
	}
	return false
}
