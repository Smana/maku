// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Smana/maku/internal/skills"
)

const (
	// maxPublicSkillStacks bounds how many stacks a GitHub public-skills search link names.
	maxPublicSkillStacks = 3
	// maxImportCandidates bounds how many trusted-source import candidates are suggested per repository.
	maxImportCandidates = 5
)

var (
	// stackSlugRE admits only lowercase ASCII letters, digits and single hyphens (1 to 32 bytes):
	// no whitespace, quotes, colons, parentheses or operators can reach the GitHub search query.
	stackSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	// blockedSearchWords are GitHub search boolean operators that are refused as stack names.
	blockedSearchWords = []string{"and", "or", "not"}
)

// stackDisplay maps known stack slugs to their human display names.
var stackDisplay = map[string]string{
	"aws":            "AWS",
	"azure":          "Azure",
	"bash":           "Bash",
	"c":              "C",
	"ci":             "CI",
	"cpp":            "C++",
	"csharp":         "C#",
	"docker":         "Docker",
	"flux":           "Flux",
	"gcp":            "GCP",
	"github-actions": "GitHub Actions",
	"go":             "Go",
	"graphql":        "GraphQL",
	"helm":           "Helm",
	"java":           "Java",
	"javascript":     "JavaScript",
	"kotlin":         "Kotlin",
	"kubernetes":     "Kubernetes",
	"nextjs":         "Next.js",
	"node":           "Node.js",
	"opentofu":       "OpenTofu",
	"postgres":       "PostgreSQL",
	"python":         "Python",
	"react":          "React",
	"ruby":           "Ruby",
	"rust":           "Rust",
	"shell":          "Shell",
	"sql":            "SQL",
	"terraform":      "Terraform",
	"typescript":     "TypeScript",
}

// PublicSkillsSearch is a safe browser link to a ready-made GitHub search for public Agent Skills
// (recommendations Stage 3). Maku runs no server-side search and fetches no external text.
type PublicSkillsSearch struct {
	Label  string   `json:"label"`
	URL    string   `json:"url"`
	Stacks []string `json:"stacks,omitempty"`
}

// PublicSkillsLink builds a browser-only GitHub repository search link for the given stacks.
// Each stack is strictly sanitized to a safe alphanumeric slug (rejecting search syntax, operators,
// and non-slug strings), deduplicated, and bounded to at most 3 stacks. Returns nil when no valid
// stack remains.
func PublicSkillsLink(stacks []string) *PublicSkillsSearch {
	cleaned := sanitizeStacks(stacks, maxPublicSkillStacks)
	if len(cleaned) == 0 {
		return nil
	}
	v := url.Values{}
	v.Set("q", "SKILL.md "+strings.Join(cleaned, " "))
	v.Set("type", "repositories")
	return &PublicSkillsSearch{
		Label:  fmt.Sprintf("Browse public %s skills on GitHub", formatStackList(cleaned)),
		URL:    "https://github.com/search?" + v.Encode(),
		Stacks: cleaned,
	}
}

func sanitizeStacks(raw []string, limit int) []string {
	var out []string
	for _, s := range raw {
		slug := strings.ToLower(strings.TrimSpace(s))
		if slug == "" || len(slug) > 32 || !stackSlugRE.MatchString(slug) || slices.Contains(blockedSearchWords, slug) {
			continue
		}
		if slices.Contains(out, slug) {
			continue
		}
		out = append(out, slug)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func displayStack(slug string) string {
	if name, ok := stackDisplay[slug]; ok {
		return name
	}
	parts := strings.Split(slug, "-")
	for i, p := range parts {
		if p == "" {
			continue
		}
		rs := []rune(p)
		rs[0] = unicode.ToUpper(rs[0])
		parts[i] = string(rs)
	}
	return strings.Join(parts, " ")
}

func formatStackList(slugs []string) string {
	names := make([]string, len(slugs))
	for i, s := range slugs {
		names[i] = displayStack(s)
	}
	switch len(names) {
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	default:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
}

type stackRule struct {
	stack    string
	keywords []string
}

var inferRules = []stackRule{
	{stack: "terraform", keywords: []string{"terraform", "tflint", "tfsec", "terragrunt", "tofu", "opentofu"}},
	{stack: "kubernetes", keywords: []string{"kubernetes", "k8s", "kubectl", "kubeconform", "kustomize", "manifests", "cilium", "argocd"}},
	{stack: "helm", keywords: []string{"helm", "chart", "charts"}},
	{stack: "go", keywords: []string{"golangci", "gofmt", "govulncheck", "go-test", "go test", "go.mod", "internal/"}},
	{stack: "typescript", keywords: []string{"typescript", "tsc", "vitest", "eslint", "tsx", "pnpm", "vite"}},
	{stack: "python", keywords: []string{"pytest", "ruff", "mypy", "flake8", "pyproject", "python"}},
	{stack: "rust", keywords: []string{"cargo", "clippy", "rustfmt", "rustc"}},
	{stack: "docker", keywords: []string{"docker", "dockerfile", "hadolint", "buildx", "container"}},
	{stack: "github-actions", keywords: []string{".github/workflows", "actionlint"}},
	{stack: "sql", keywords: []string{"sqlfluff", "atlas", "migrations", "postgres", "psql"}},
}

// InferStacks deterministically derives canonical stack slugs from a repository's CI check names
// and changed paths, bounded to maxPublicSkillStacks.
func InferStacks(checks, paths []string) []string {
	var out []string
	add := func(stack string) {
		if !slices.Contains(out, stack) && len(out) < maxPublicSkillStacks {
			out = append(out, stack)
		}
	}
	all := make([]string, 0, len(checks)+len(paths))
	all = append(all, checks...)
	all = append(all, paths...)
	for _, item := range all {
		lower := strings.ToLower(item)
		tokens := tokenize(lower)
		for _, rule := range inferRules {
			for _, kw := range rule.keywords {
				if strings.Contains(kw, "/") || strings.Contains(kw, " ") || strings.Contains(kw, ".") {
					if strings.Contains(lower, kw) {
						add(rule.stack)
						break
					}
				} else if slices.Contains(tokens, kw) {
					add(rule.stack)
					break
				}
			}
		}
		if len(out) >= maxPublicSkillStacks {
			break
		}
	}
	return out
}

// ImportCandidate is a skill from a configured trusted source that matches a repository's recurring
// pain or inferred stack (recommendations R14).
type ImportCandidate struct {
	Repo        string `json:"repo"`
	Commit      string `json:"commit"`
	Path        string `json:"path"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MatchedOn   string `json:"matchedOn"`
}

// MatchTrustedSkills matches trusted-source entries against a repository's stacks and recurring
// pain terms (for example failing CI check names), skipping skills already installed on the default
// branch and capping the result at maxImportCandidates.
func MatchTrustedSkills(entries []skills.TrustedEntry, stacks, terms, installed []string) []ImportCandidate {
	if len(entries) == 0 || (len(stacks) == 0 && len(terms) == 0) {
		return nil
	}
	have := make(map[string]bool, len(installed))
	for _, n := range installed {
		have[strings.ToLower(strings.TrimSpace(n))] = true
	}
	cleanStacks := sanitizeStacks(stacks, maxPublicSkillStacks*2)
	var cleanTerms []string
	for _, t := range terms {
		for _, tok := range tokenize(strings.ToLower(t)) {
			if len(tok) >= 3 && !slices.Contains(blockedSearchWords, tok) && !slices.Contains(cleanTerms, tok) {
				cleanTerms = append(cleanTerms, tok)
			}
		}
	}
	var out []ImportCandidate
	seen := map[string]bool{}
	for _, e := range entries {
		if !skills.ValidName(e.Name) || !skills.ValidCommit(e.Commit) || e.Repo == "" || e.Path == "" {
			continue
		}
		key := strings.ToLower(e.Name)
		if have[key] || seen[key] {
			continue
		}
		haystack := tokenize(strings.ToLower(e.Name + " " + e.Description))
		matched := ""
		for _, term := range cleanTerms {
			if slices.Contains(haystack, term) {
				matched = "Matches recurring check: " + term
				break
			}
		}
		if matched == "" {
			for _, st := range cleanStacks {
				stTokens := tokenize(st)
				if len(stTokens) > 0 && containsAll(haystack, stTokens) {
					matched = "Matches stack: " + displayStack(st)
					break
				}
			}
		}
		if matched == "" {
			continue
		}
		seen[key] = true
		out = append(out, ImportCandidate{
			Repo:        e.Repo,
			Commit:      e.Commit,
			Path:        e.Path,
			Name:        e.Name,
			Description: e.Description,
			MatchedOn:   matched,
		})
		if len(out) >= maxImportCandidates {
			break
		}
	}
	return out
}

func tokenize(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
}

func containsAll(haystack, needles []string) bool {
	for _, n := range needles {
		if !slices.Contains(haystack, n) {
			return false
		}
	}
	return true
}
