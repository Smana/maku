// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"context"
	"errors"
	"path"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/factory/skillrequest"
	"github.com/Smana/maku/internal/factory/skillsource"
	"github.com/Smana/maku/internal/skills"
)

// The skill request refusals (skills design D15, recommendations R14), words in internal/factory/reasons.
const (
	ReasonSkillRequestInvalid       = "skill_request_invalid"
	ReasonSkillRequestNotMaintainer = "skill_request_not_maintainer"
	ReasonSkillRequestUnsupported   = "skill_request_unsupported"
	ReasonSkillSourceUntrusted      = "skill_source_untrusted"
)

// skillRequestCounter is the part of fmetrics.Set intake counts skill requests on.
type skillRequestCounter interface {
	SkillRequest(ctx context.Context, kind, outcome string)
}

// skillRequestOf reads body's skill request for requester on rc, checking trustedSources for
// imports and sanitising a generate request's sentence with clean (sanitize.Text when nil). spec is
// nil for an ordinary issue; reason is set when the request must be refused. kind is a closed word,
// safe as a metric label; the parse error's text quotes the request and is never kept.
func skillRequestOf(rc *config.Repository, trustedSources []config.TrustedSource, requester, body string, clean func(string) (string, sanitize.Report)) (spec *v1alpha1.TaskSkillRequest, kind, reason string) {
	r, isRequest, err := skillrequest.Parse(body)
	switch {
	case !isRequest:
		return nil, "", ""
	case errors.Is(err, skillrequest.ErrInvalid):
		return nil, string(r.Kind), ReasonSkillRequestInvalid
	case !rc.IsMaintainer(requester):
		return nil, string(r.Kind), ReasonSkillRequestNotMaintainer
	case r.Kind == skillrequest.Remove:
		return &v1alpha1.TaskSkillRequest{Kind: v1alpha1.SkillRequestRemove, Name: r.Name}, string(r.Kind), ""
	case r.Kind == skillrequest.Import:
		if !skills.ValidName(path.Base(r.Source.Path)) {
			return nil, string(r.Kind), ReasonSkillRequestInvalid
		}
		if _, ok := skillsource.MatchTrusted(trustedSources, r.Source.Repository, r.Source.Path); !ok {
			return nil, string(r.Kind), ReasonSkillSourceUntrusted
		}
		return &v1alpha1.TaskSkillRequest{
			Kind: v1alpha1.SkillRequestImport,
			Source: &v1alpha1.TaskSkillSource{
				Repository: r.Source.Repository,
				Path:       r.Source.Path,
				Ref:        r.Source.Ref,
			},
			Roles: r.Roles,
		}, string(r.Kind), ""
	case r.Kind != skillrequest.Generate:
		return nil, string(r.Kind), ReasonSkillRequestUnsupported
	}
	if clean == nil {
		clean = sanitize.Text
	}
	sentence, rep := clean(r.Sentence)
	sentence = strings.Join(strings.Fields(sentence), " ")
	if rep.Withheld || sentence == "" || len(sentence) > skillrequest.MaxSentence {
		return nil, string(r.Kind), ReasonSkillRequestInvalid
	}
	return &v1alpha1.TaskSkillRequest{Kind: v1alpha1.SkillRequestGenerate, Sentence: sentence}, string(r.Kind), ""
}

func (p *IssuePoller) countSkillRequest(ctx context.Context, kind, outcome string) {
	if p.Skills != nil {
		p.Skills.SkillRequest(ctx, kind, outcome)
	}
}
