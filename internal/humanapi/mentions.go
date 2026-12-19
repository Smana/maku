// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

// MentionStore persists per-login unread @mentions from team_comment events and reads recent team
// comments. *store.Store implements it.
type MentionStore interface {
	RecordMentions(ctx context.Context, roomID string, seq int64, authorLogin string, targets []string) (int, error)
	UnreadMentions(ctx context.Context, login, roomFilter string) ([]store.TeamMention, error)
	MarkMentionsRead(ctx context.Context, roomID, login string, now time.Time) (int64, error)
	LatestTeamComments(ctx context.Context, roomID string, limit int) ([]envelope.Event, error)
}

var (
	_ MentionStore    = (*store.Store)(nil)
	_ MentionRecorder = (*store.Store)(nil)
)

var errMentionsUnavailable = errors.New("mentions unavailable")

const (
	maxParticipantComments = 50
	maxParticipantScan     = 50
)

func validHumanGitHubLogin(s string) bool {
	return envelope.ValidLogin(s) && !strings.HasSuffix(s, "[bot]")
}

// actorAuthorLogin resolves p's linked GitHub login in room for team_comment attribution, mention
// reads, and inbox mention folding. Returns "" when unlinked, inactive, sponsored, non-human, or unverified.
func (s *Server) actorAuthorLogin(ctx context.Context, room *v1alpha1.Room, p authn.Principal) string {
	if p.Sponsored || p.Kind != envelope.ActorHuman || s.Identity == nil {
		return ""
	}
	if room != nil && room.Spec.Repository != "" {
		rctx, cancel := context.WithTimeout(ctx, accessWait)
		defer cancel()
		login, err := s.Identity.Login(rctx, p.Sub, room.Spec.Repository)
		switch {
		case errors.Is(err, ghidentity.ErrInactive):
			return ""
		case err == nil:
			if validHumanGitHubLogin(login) {
				return strings.ToLower(login)
			}
			return ""
		}
	}
	if login, ok := s.Identity.CachedLogin(p.Sub); ok && validHumanGitHubLogin(login) {
		return strings.ToLower(login)
	}
	return ""
}

// markMentionsRead serves POST /api/rooms/{id}/mentions/read: marks the caller's unread
// team_mentions in {id} as read after verifying they may read the room. Refused to direct MCP
// clients (D15), sponsored principals, and non-humans.
func (s *Server) markMentionsRead(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	if p.Sponsored || p.Kind != envelope.ActorHuman || !memberPrincipal.MatchString(p.ID) || s.isMCPClient(p) {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	id := r.PathValue("id")
	if !envelope.ValidID(id) {
		http.Error(w, errNoSuchRoom.Error(), http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	room, _, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	if s.Mentions == nil {
		http.Error(w, errMentionsUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	login := s.actorAuthorLogin(ctx, room, p)
	var marked int64
	if login != "" {
		marked, err = s.Mentions.MarkMentionsRead(ctx, room.Name, login, s.now())
		if err != nil {
			s.log().WarnContext(ctx, "mark mentions read failed", "room", room.Name, errAttr(err))
			http.Error(w, errMentionsUnavailable.Error(), http.StatusServiceUnavailable)
			return
		}
		if marked > 0 && s.Metrics != nil {
			via := "cli"
			if s.isWebUI(p) {
				via = "web"
			}
			s.Metrics.Mention(ctx, via, "read", marked)
		}
	}
	writeJSON(w, struct {
		Read int64 `json:"read"`
	}{Read: marked})
}

// roomParticipants serves GET /api/rooms/{id}/participants: a deduplicated sorted list of valid
// lowercase GitHub user logins associated with the room, for the Team panel's @mention picker.
func (s *Server) roomParticipants(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return
	}
	id := r.PathValue("id")
	if !envelope.ValidID(id) {
		http.Error(w, errNoSuchRoom.Error(), http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	room, st, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	seen := map[string]struct{}{}
	addLogin := func(raw string) {
		raw = strings.TrimSpace(raw)
		if !validHumanGitHubLogin(raw) {
			return
		}
		seen[strings.ToLower(raw)] = struct{}{}
	}
	addPrincipal := func(principal string) {
		if s.Identity == nil {
			return
		}
		if sub, ok := strings.CutPrefix(principal, "human:"); ok && sub != "" {
			if login, cached := s.Identity.CachedLogin(sub); cached {
				addLogin(login)
			}
		}
	}

	if t := room.Status.Task; t != nil {
		addLogin(t.IssueAuthor)
		addLogin(t.LabelledBy)
		addLogin(t.PRAuthor)
		for _, rev := range t.PRReviewers {
			addLogin(rev)
		}
	}
	for _, approver := range policy.GitHubApprovers(room) {
		addLogin(approver)
	}
	addPrincipal(room.Spec.Owner)
	for _, m := range room.Spec.Members {
		if login, ok := strings.CutPrefix(m.Principal, v1alpha1.GitHubMemberPrefix); ok {
			addLogin(login)
		} else {
			addPrincipal(m.Principal)
		}
	}

	collectEvent := func(ev envelope.Event) {
		if ev.Actor.Kind == envelope.ActorHuman {
			addPrincipal(ev.Actor.ID)
		}
		if ev.Type == envelope.Message {
			var mp envelope.MessagePayload
			if json.Unmarshal(ev.Payload, &mp) == nil && mp.Kind == envelope.KindTeamComment {
				for _, m := range mp.Mentions {
					addLogin(m)
				}
			}
		}
	}
	if s.Mentions != nil {
		comments, err := s.Mentions.LatestTeamComments(ctx, room.Name, maxParticipantComments)
		if err != nil {
			s.log().WarnContext(ctx, "participants: latest team comments unread", "room", room.Name, errAttr(err))
		} else {
			for _, ev := range comments {
				collectEvent(ev)
			}
		}
	}
	if s.Log != nil {
		after := max(int64(0), st.LastSeq-maxParticipantScan)
		evs, err := s.Log.Range(ctx, room.Name, after, maxParticipantScan)
		if err != nil {
			s.log().WarnContext(ctx, "participants: room events unread", "room", room.Name, errAttr(err))
		} else {
			for _, ev := range evs {
				collectEvent(ev)
			}
		}
	}

	out := make([]string, 0, len(seen))
	for login := range seen {
		out = append(out, login)
	}
	slices.Sort(out)
	writeJSON(w, struct {
		Participants []string `json:"participants"`
	}{Participants: out})
}

// mentionLoader fetches the caller's unread team_mentions at most once per request across rooms.
type mentionLoader struct {
	s          *Server
	p          authn.Principal
	roomFilter string
	loaded     bool
	tries      int
	byRoom     map[string][]store.TeamMention
}

func (l *mentionLoader) forRoom(ctx context.Context, room *v1alpha1.Room) []store.TeamMention {
	if l == nil || l.s.Mentions == nil || l.p.Sponsored || l.p.Kind != envelope.ActorHuman {
		return nil
	}
	if !l.loaded {
		if l.tries >= maxLoginTries {
			return nil
		}
		l.tries++
		login := l.s.actorAuthorLogin(ctx, room, l.p)
		if login == "" {
			return nil
		}
		l.loaded = true
		rows, err := l.s.Mentions.UnreadMentions(ctx, login, l.roomFilter)
		if err != nil {
			l.s.log().WarnContext(ctx, "unread mentions unreadable", errAttr(err))
			return nil
		}
		l.byRoom = make(map[string][]store.TeamMention)
		for _, m := range rows {
			l.byRoom[m.RoomID] = append(l.byRoom[m.RoomID], m)
		}
	}
	return l.byRoom[room.Name]
}

// mentionNeed builds a summary.Need for the newest unread mention in room. Never includes comment
// text: only the validated author login and unread count.
func mentionNeed(room *v1alpha1.Room, roomURL string, ms []store.TeamMention) (summary.Need, bool) {
	if len(ms) == 0 || room == nil {
		return summary.Need{}, false
	}
	m := ms[0]
	author := ""
	if validHumanGitHubLogin(m.AuthorLogin) {
		author = strings.ToLower(m.AuthorLogin)
	}
	var what string
	switch {
	case author != "" && len(ms) == 1:
		what = "@" + author + " mentioned you in Team"
	case author != "":
		what = fmt.Sprintf("@%s mentioned you in Team (%d unread)", author, len(ms))
	case len(ms) == 1:
		what = "you were mentioned in Team"
	default:
		what = fmt.Sprintf("you were mentioned in Team (%d unread)", len(ms))
	}
	targetURL := roomURL + "#team"
	n := summary.Need{
		Kind:   summary.NeedMention,
		Type:   summary.NeedType(summary.NeedMention),
		ID:     strconv.FormatInt(m.Seq, 10),
		What:   what,
		URL:    targetURL,
		Room:   room.Name,
		Author: author,
		At:     m.CreatedAt,
		Action: summary.NeedAction{
			Kind:  "comment",
			Label: "open Team discussion",
			URL:   targetURL,
		},
		Source: summary.NeedSource{Kind: "mention", Seq: m.Seq},
	}
	if t := room.Status.Task; t != nil {
		n.Issue = int(t.Issue)
		n.PR = int(t.PR)
	}
	return n, true
}
