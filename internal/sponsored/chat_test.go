// SPDX-License-Identifier: Apache-2.0

package sponsored

import "testing"

func TestParseChat(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want ChatIdentity
		ok   bool
	}{
		"slack canonical":   {"chat:slack:T123/U456", ChatIdentity{"slack", "T123", "U456"}, true},
		"teams":             {"chat:teams:tenant-1/oid-2", ChatIdentity{"teams", "tenant-1", "oid-2"}, true},
		"matrix":            {"chat:matrix:matrix.org/alice", ChatIdentity{"matrix", "matrix.org", "alice"}, true},
		"slack alias":       {"slack:T123/U456", ChatIdentity{"slack", "T123", "U456"}, true},
		"unknown provider":  {"chat:discord:g/u", ChatIdentity{}, false},
		"empty workspace":   {"chat:teams:/oid", ChatIdentity{}, false},
		"empty user":        {"chat:teams:tenant/", ChatIdentity{}, false},
		"no slash":          {"chat:teams:tenant", ChatIdentity{}, false},
		"no provider":       {"chat:T1/U1", ChatIdentity{}, false},
		"control char":      {"chat:teams:ten\nant/oid", ChatIdentity{}, false},
		"traversal":         {"chat:matrix:a/..", ChatIdentity{}, false},
		"extra slash":       {"chat:matrix:a/b/c", ChatIdentity{}, false},
		"backslash":         {`chat:matrix:a\b/c`, ChatIdentity{}, false},
		"slack bad team":    {"chat:slack:X1/U456", ChatIdentity{}, false},
		"slack alias bad":   {"slack:T123/x", ChatIdentity{}, false},
		"other prefix":      {"github:alice", ChatIdentity{}, false},
		"empty":             {"", ChatIdentity{}, false},
		"slack alias empty": {"slack:", ChatIdentity{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ParseChatIdentity(tc.in)
			if (err == nil) != tc.ok || got != tc.want {
				t.Fatalf("ParseChatIdentity(%q) = %+v, %v; want %+v ok=%v", tc.in, got, err, tc.want, tc.ok)
			}
		})
	}
}

func TestChatIdentityNormalizes(t *testing.T) {
	id, err := ParseChatIdentity("slack:T123/U456")
	if err != nil || id.String() != "chat:slack:T123/U456" {
		t.Fatalf("got %q, %v", id.String(), err)
	}
	if team, user, ok := SlackParts("chat:slack:T123/U456"); !ok || team != "T123" || user != "U456" {
		t.Fatalf("SlackParts = %q %q %v", team, user, ok)
	}
	if _, _, ok := SlackParts("chat:teams:a/b"); ok {
		t.Fatal("SlackParts accepted teams")
	}
}
