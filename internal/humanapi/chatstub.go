// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"strconv"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
)

// Lock 3 on reads (v5 §2.2 item 5): a room on a private repository can be filed from the web UI or
// maku and then be read from chat (my tasks, inbox, a thread's status or changes). While a chat
// provider's allowPrivateRepos is false, every read its principal makes answers such a room as a
// stub: its id, restricted and the Room UI link, with no title, repository, summary or diff, since
// a SaaS chat platform keeps what it is shown.

// chatStub is an internal room as a restricted chat principal reads it.
type chatStub struct {
	Room       string `json:"room"`
	Restricted bool   `json:"restricted"`
	URL        string `json:"url"`
}

// taskStub is task's answer for a restricted room: the stub under task/v1.
type taskStub struct {
	APIVersion string `json:"apiVersion"`
	chatStub
}

// restrictedRoom is a room read's refusal that is not one: the read answers the stub instead.
type restrictedRoom struct{ stub chatStub }

func (r restrictedRoom) Error() string { return "restricted: " + r.stub.Room }

// chatStubOf is room as p may read it when p is a chat provider's principal with Lock 3 off and the
// room is not public (an unclassified room counts as internal); false means p reads it in full.
func (s *Server) chatStubOf(p authn.Principal, room *v1alpha1.Room) (chatStub, bool) {
	if room == nil {
		return chatStub{}, false
	}
	return s.chatStubFor(p, room.Name, room.Spec.DataClass)
}

// chatStubFor is chatStubOf for a room known by its id and dataClass, as a room row carries them.
func (s *Server) chatStubFor(p authn.Principal, name, dataClass string) (chatStub, bool) {
	if !p.Sponsored {
		return chatStub{}, false
	}
	cfg, ok := s.chatProviderOf(p.ID)
	if !ok || cfg.AllowPrivateRepos || dataClass == "public" {
		return chatStub{}, false
	}
	return chatStub{Room: name, Restricted: true, URL: s.PublicURL + "/r/" + name}, true
}

// chatStubText is the one line a restricted read shows for stubs, each link the room page's.
func chatStubText(stubs []chatStub) string {
	if len(stubs) == 0 {
		return ""
	}
	line := "1 task on a private repository: open it in the web UI:"
	if len(stubs) > 1 {
		line = strconv.Itoa(len(stubs)) + " tasks on a private repository: open them in the web UI:"
	}
	for _, st := range stubs {
		line += " " + st.URL
	}
	return line + "\n"
}
