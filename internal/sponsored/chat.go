// SPDX-License-Identifier: Apache-2.0

package sponsored

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// ChatProviders are the chat providers an identity may name; anything else is refused.
var ChatProviders = []string{"slack", "teams", "matrix"}

// ChatIdentity is a chat user as a sponsored principal names them: the provider, the workspace
// (Slack team, Teams tenant, Matrix homeserver) and the user in it.
type ChatIdentity struct {
	Provider, Workspace, User string
}

// ErrBadChatIdentity is an onBehalfOf that is not chat:<provider>:<workspace>/<user> or its
// slack:<team>/<user> alias.
var ErrBadChatIdentity = errors.New("not a chat identity: chat:<provider>:<workspace>/<user> or slack:<team>/<user>")

var (
	// chatPartRE is one workspace or user id: printable ASCII with no separator, control character
	// or path character, at most 128. ".." is refused separately.
	chatPartRE  = regexp.MustCompile(`^[A-Za-z0-9._=@+-]{1,128}$`)
	slackTeamRE = regexp.MustCompile(`^T[A-Z0-9]{2,20}$`)
	slackUserRE = regexp.MustCompile(`^[UW][A-Z0-9]{2,20}$`)
)

// IsChatProvider reports whether p is one of ChatProviders.
func IsChatProvider(p string) bool { return slices.Contains(ChatProviders, p) }

// ValidChatParts reports whether the three parts make a chat identity: a known provider, and a
// workspace and user of the safe charset (Slack's are held to its T… and U…/W… shapes).
func ValidChatParts(provider, workspace, user string) bool {
	if !IsChatProvider(provider) || !chatPartRE.MatchString(workspace) || !chatPartRE.MatchString(user) ||
		strings.Contains(workspace, "..") || strings.Contains(user, "..") {
		return false
	}
	return provider != "slack" || (slackTeamRE.MatchString(workspace) && slackUserRE.MatchString(user))
}

// ParseChatIdentity reads the canonical chat:<provider>:<workspace>/<user>, or the legacy
// slack:<team>/<user>, which it normalizes to provider "slack". It is the one parser the broker
// and the factory share.
func ParseChatIdentity(s string) (ChatIdentity, error) {
	var provider, rest string
	if r, ok := strings.CutPrefix(s, "chat:"); ok {
		var found bool
		if provider, rest, found = strings.Cut(r, ":"); !found {
			return ChatIdentity{}, ErrBadChatIdentity
		}
	} else if r, ok := strings.CutPrefix(s, "slack:"); ok {
		provider, rest = "slack", r
	} else {
		return ChatIdentity{}, ErrBadChatIdentity
	}
	workspace, user, ok := strings.Cut(rest, "/")
	if !ok || !ValidChatParts(provider, workspace, user) {
		return ChatIdentity{}, ErrBadChatIdentity
	}
	return ChatIdentity{Provider: provider, Workspace: workspace, User: user}, nil
}

// String is the canonical form, chat:<provider>:<workspace>/<user>.
func (c ChatIdentity) String() string { return FormatChatIdentity(c.Provider, c.Workspace, c.User) }

// FormatChatIdentity is the canonical chat:<provider>:<workspace>/<user>. It does not validate.
func FormatChatIdentity(provider, workspace, user string) string {
	return "chat:" + provider + ":" + workspace + "/" + user
}

// SlackParts is the Slack team and user of an identity in either form; ok is false when s is not
// a valid identity or names another provider.
func SlackParts(s string) (team, user string, ok bool) {
	id, err := ParseChatIdentity(s)
	if err != nil || id.Provider != "slack" {
		return "", "", false
	}
	return id.Workspace, id.User, true
}
