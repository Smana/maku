// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/Smana/maku/internal/skills"
)

func skillsPath(repository string) string {
	owner, name, _ := strings.Cut(repository, "/")
	return "/v1/skills/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

// Skills is GET /v1/skills/{owner}/{name} with accessToken, the caller's own or, under human.mode
// local, the broker's (D33): every marked run skill on the repository's default branch, without text. A refusal is an ErrRefused with its bounded reason.
func (f Factory) Skills(ctx context.Context, accessToken, repository string) (skills.Listing, error) {
	var out skills.Listing
	err := f.call(ctx, http.MethodGet, accessToken, skillsPath(repository), http.NoBody, &out)
	return out, err
}

func skillSourcesPath(repository string) string {
	owner, name, _ := strings.Cut(repository, "/")
	return "/v1/skill-sources/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

// Skill is GET /v1/skills/{owner}/{name}/{skill} with the caller's own token: one marked run skill
// and its SKILL.md text. A name not on the default branch is an ErrRefused with Status 404.
func (f Factory) Skill(ctx context.Context, accessToken, repository, name string) (skills.ListedSkill, error) {
	var out skills.ListedSkill
	err := f.call(ctx, http.MethodGet, accessToken, skillsPath(repository)+"/"+url.PathEscape(name), http.NoBody, &out)
	return out, err
}

// TrustedSkills is GET /v1/skill-sources/{owner}/{name} with accessToken: resolved skills from the
// factory's configured skills.trustedSources, pinned to commits (recommendations R14).
func (f Factory) TrustedSkills(ctx context.Context, accessToken, repository string) (skills.TrustedListing, error) {
	var out skills.TrustedListing
	err := f.call(ctx, http.MethodGet, accessToken, skillSourcesPath(repository), http.NoBody, &out)
	return out, err
}
