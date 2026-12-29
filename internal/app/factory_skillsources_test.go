// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-github/v92/github"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

// fakeOther is one other repository at one commit.
type fakeOther struct {
	sha      string
	subtrees map[string]string            // dir → its tree sha
	trees    map[string][]forge.TreeEntry // tree sha → its entries
	files    map[string]string            // path → text; "dir/" paths answer ErrNotAFile
	info     forge.RepositoryInfo
	reads    int
	refErr   error
}

func (f *fakeOther) ResolveRef(context.Context, string) (string, error) { return f.sha, f.refErr }

func (f *fakeOther) SubtreeSHA(_ context.Context, _, dir string) (string, bool, error) {
	s, ok := f.subtrees[dir]
	return s, ok, nil
}

func (f *fakeOther) Tree(_ context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error) {
	if recursive {
		return nil, false, errors.New("a recursive read")
	}
	return f.trees[sha], false, nil
}

func (f *fakeOther) FileAtCommit(_ context.Context, _, path string) (forge.FileContent, bool, error) {
	f.reads++
	if path == "skills/pdf" {
		return forge.FileContent{}, false, forge.ErrNotAFile
	}
	text, ok := f.files[path]
	return forge.FileContent{Bytes: []byte(text)}, ok, nil
}

func (f *fakeOther) Blob(context.Context, string) ([]byte, error) { return nil, nil }

func (f *fakeOther) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) { return f.info, nil }

func TestTheSkillSourceReaderListsDirectoriesOnly(t *testing.T) {
	sha := "1111111111111111111111111111111111111111"
	root := []forge.TreeEntry{{Path: "skills", Type: "tree"}, {Path: "README.md", Type: "blob"}}
	var many []forge.TreeEntry
	for i := range maxSourceDirs + 10 {
		many = append(many, forge.TreeEntry{Path: fmt.Sprintf("s%03d", i), Type: "tree"})
	}
	under := []forge.TreeEntry{{Path: "pdf", Type: "tree"}, {Path: "LICENSE", Type: "blob"}, {Path: "sub", Type: "commit"}}
	o := &fakeOther{sha: sha, subtrees: map[string]string{"skills": "t-skills", "many": "t-many"},
		trees: map[string][]forge.TreeEntry{sha: root, "t-skills": under, "t-many": many}}
	rd := skillSourceReader{other: func(string) (otherRepo, error) { return o, nil }}

	for dir, want := range map[string][]string{"": {"skills"}, "skills": {"pdf"}} {
		got, err := rd.Tree(t.Context(), "a/b", sha, dir)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Tree(%q) = %v, %v, want %v", dir, got, err, want)
		}
	}
	if got, _ := rd.Tree(t.Context(), "a/b", sha, "many"); len(got) != maxSourceDirs {
		t.Errorf("Tree lists %d directories, want the %d bound", len(got), maxSourceDirs)
	}
	if _, err := rd.Tree(t.Context(), "a/b", sha, "absent"); err == nil {
		t.Error("an absent directory lists as empty, not unavailable")
	}
	if _, found, err := rd.File(t.Context(), "a/b", sha, "skills/pdf"); found || err != nil {
		t.Errorf("a directory read as a file: found %v err %v", found, err)
	}
}

func TestATrustedSourceIsPublicOnlyWhenGitHubSaysSo(t *testing.T) {
	for _, tc := range []struct {
		info forge.RepositoryInfo
		want bool
	}{
		{forge.RepositoryInfo{FullName: "a/b", Visibility: "public"}, true},
		{forge.RepositoryInfo{FullName: "A/B", Visibility: "public"}, true},
		{forge.RepositoryInfo{FullName: "a/b", Visibility: "public", Private: true}, false},
		{forge.RepositoryInfo{FullName: "a/b", Visibility: "internal"}, false},
		{forge.RepositoryInfo{FullName: "a/b", Visibility: "private", Private: true}, false},
	} {
		o := &fakeOther{info: tc.info}
		res := newSkillSourceResolver(func(string) (otherRepo, error) { return o, nil })
		if got, _ := res.Public.Public(t.Context(), "a/b"); got != tc.want {
			t.Errorf("%+v: public %v, want %v", tc.info, got, tc.want)
		}
	}
	// A renamed source answers through GitHub's redirect under its new name: unavailable, not public.
	renamed := &fakeOther{sha: "1111111111111111111111111111111111111111", info: forge.RepositoryInfo{FullName: "a/renamed", Visibility: "public"}}
	res := newSkillSourceResolver(func(string) (otherRepo, error) { return renamed, nil })
	if ok, err := res.Public.Public(t.Context(), "a/b"); ok || err == nil {
		t.Errorf("a renamed source: public %v, err %v; want an error", ok, err)
	}
	if srcs := res.Resolve(t.Context(), []config.TrustedSource{{Repo: "a/b"}}); len(srcs) != 1 || !srcs[0].Unavailable || srcs[0].Why != "visibility_unread" {
		t.Errorf("a renamed source resolves %+v, want unavailable", srcs)
	}
	failing := newSkillSourceResolver(func(string) (otherRepo, error) { return nil, errors.New("not owner/name") })
	if srcs := failing.Resolve(t.Context(), []config.TrustedSource{{Repo: "a/b"}}); len(srcs) != 1 || !srcs[0].Unavailable {
		t.Fatalf("an unreadable source %+v, want unavailable", srcs)
	}
}

func TestOneSkillSourceResolverPerConnection(t *testing.T) {
	a, b := &forge.GitHub{}, &forge.GitHub{}
	conns := map[string]*forge.GitHub{"o/r": a}
	s := &skillSourceResolvers{conn: func(repo string) (*forge.GitHub, bool) {
		gh, ok := conns[strings.ToLower(repo)] // as repoConns.get reads it
		return gh, ok
	}}
	first := s.For(t.Context(), "o/r")
	if first == nil || s.For(t.Context(), "O/R") != first {
		t.Fatal("a repository's resolver is not kept across drafts")
	}
	conns["o/r"] = b
	if s.For(t.Context(), "o/r") == first {
		t.Error("a new connection keeps the old connection's resolver")
	}
	if s.For(t.Context(), "x/y") != nil {
		t.Error("a repository not served has a resolver")
	}
}

// A read GitHub refuses for good (404, 410, 422, a rename, an absent directory, a bad name) is not
// retried; any other failed read is.
func TestASourceReadIsTransientUnlessGitHubRefusesIt(t *testing.T) {
	sha := "1111111111111111111111111111111111111111"
	status := func(code int) error {
		return fmt.Errorf("forge: resolve: %w", &github.ErrorResponse{Response: &http.Response{StatusCode: code}, Message: "m"})
	}
	pub := forge.RepositoryInfo{FullName: "a/b", Visibility: "public"}
	for name, tc := range map[string]struct {
		other     func(string) (otherRepo, error)
		src       config.TrustedSource
		why       string
		transient bool
	}{
		"a ref not found": {other: func(string) (otherRepo, error) { return &fakeOther{info: pub, refErr: status(404)}, nil },
			src: config.TrustedSource{Repo: "a/b", Ref: "v9"}, why: "ref_unresolved"},
		"a ref GitHub cannot process": {other: func(string) (otherRepo, error) { return &fakeOther{info: pub, refErr: status(422)}, nil },
			src: config.TrustedSource{Repo: "a/b", Ref: "v9"}, why: "ref_unresolved"},
		"a server error on the ref": {other: func(string) (otherRepo, error) { return &fakeOther{info: pub, refErr: status(502)}, nil },
			src: config.TrustedSource{Repo: "a/b"}, why: "ref_unresolved", transient: true},
		"a rate limit on the ref": {other: func(string) (otherRepo, error) {
			return &fakeOther{info: pub, refErr: fmt.Errorf("forge: resolve: %w", &github.RateLimitError{Message: "slow down"})}, nil
		}, src: config.TrustedSource{Repo: "a/b"}, why: "ref_unresolved"},
		"a renamed source": {other: func(string) (otherRepo, error) {
			return &fakeOther{sha: sha, info: forge.RepositoryInfo{FullName: "a/renamed", Visibility: "public"}}, nil
		}, src: config.TrustedSource{Repo: "a/b"}, why: "visibility_unread"},
		"an absent directory": {other: func(string) (otherRepo, error) { return &fakeOther{sha: sha, info: pub}, nil },
			src: config.TrustedSource{Repo: "a/b", Path: "absent"}, why: "tree_unreadable"},
		"no client for the name": {other: func(string) (otherRepo, error) { return nil, errors.New("not owner/name") },
			src: config.TrustedSource{Repo: "a/b"}, why: "visibility_unread"},
	} {
		t.Run(name, func(t *testing.T) {
			got := newSkillSourceResolver(tc.other).Resolve(t.Context(), []config.TrustedSource{tc.src})
			if len(got) != 1 || !got[0].Unavailable || got[0].Why != tc.why || got[0].Transient != tc.transient {
				t.Fatalf("got %+v, want unavailable %s transient %v", got, tc.why, tc.transient)
			}
		})
	}
}
