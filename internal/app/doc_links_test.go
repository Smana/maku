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
	docPath  = regexp.MustCompile(`\bdocs/[\w./-]+\.md\b`)
	siteLink = regexp.MustCompile(`https://maku\.build/docs/([\w/-]*)(?:#([\w-]+))?`)
	heading  = regexp.MustCompile(`(?m)^#+ +(.*?)(?: *\{#([\w-]+)\})?$`)
	notSlug  = regexp.MustCompile(`[^\w\s-]`)
)

// Every documentation page a binary's text names exists: a site link's page and anchor, or a file of
// this repository. The pages moved to the site once, and the messages kept the old paths.
func TestPrintedDocLinksOpen(t *testing.T) {
	const root = "../.."
	elsewhere := map[string]bool{"docs/drill/injection.md": true} // a file of the repository a drill runs on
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
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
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
