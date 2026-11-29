// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Smana/maku/internal/chat"
)

// memStore is chat.ThreadStore in memory, recording what each call was sent.
type memStore struct {
	rows    map[string]chat.Thread
	puts    []chat.Thread
	patches []chat.ThreadPatch
}

func (m *memStore) Put(_ context.Context, t chat.Thread) error {
	m.puts = append(m.puts, t)
	old := m.rows[t.Room]
	t.EndMessage, t.DoneMentioned, t.Coordination = old.EndMessage, old.DoneMentioned, old.Coordination
	m.rows[t.Room] = t
	return nil
}

func (m *memStore) ByThread(context.Context, string, string) ([]chat.Thread, error) { return nil, nil }

func (m *memStore) ByRoom(_ context.Context, room string) (chat.Thread, bool, error) {
	t, ok := m.rows[room]
	return t, ok, nil
}

func (m *memStore) Patch(_ context.Context, room string, p chat.ThreadPatch) (bool, error) {
	m.patches = append(m.patches, p)
	t, ok := m.rows[room]
	if !ok {
		return false, nil
	}
	if p.EndMessage != nil {
		t.EndMessage = *p.EndMessage
	}
	if p.DoneMentioned != nil {
		t.DoneMentioned = *p.DoneMentioned
	}
	if p.Coordination != nil {
		t.Coordination = *p.Coordination
	}
	m.rows[room] = t
	return true, nil
}

// The adapter's thread map is the broker's store: Put sends the binding alone, whatever state the
// caller's row carries; the end line, the done mention and the coordination marker go by Patch; a row
// read back maps the wire's "parent" token to a coordination thread.
func TestBrokerThreads(t *testing.T) {
	ctx := context.Background()
	st := &memStore{rows: map[string]chat.Thread{}}
	th := BrokerThreads{Store: st}

	full := Thread{Channel: "C03", TS: "1729.0001", Repository: "Smana/a", Author: "U01REQ", Filer: "U02DEF",
		EndTS: "1729.0009", DoneMentioned: true, Coordination: true}
	if err := th.Put(ctx, "aaaaaaaa", full); err != nil {
		t.Fatal(err)
	}
	want := chat.Thread{Channel: "C03", Thread: "1729.0001", Room: "aaaaaaaa", Repository: "Smana/a", Author: "U01REQ", Filer: "U02DEF"}
	if !reflect.DeepEqual(st.puts, []chat.Thread{want}) {
		t.Fatalf("put sent %+v, want the binding only %+v", st.puts, want)
	}
	if got, ok, _ := th.Get(ctx, "aaaaaaaa"); !ok || got.EndTS != "" || got.DoneMentioned || got.Coordination {
		t.Fatalf("a Put set state: %+v %v", got, ok)
	}

	end, done, marker := "1729.0009", true, coordinationParent
	if err := th.Patch(ctx, "aaaaaaaa", chat.ThreadPatch{EndMessage: &end, DoneMentioned: &done, Coordination: &marker}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := th.Get(ctx, "aaaaaaaa")
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if want := full; got != want {
		t.Fatalf("read back %+v, want %+v", got, want)
	}

	if _, ok, err := th.Get(ctx, "bbbbbbbb"); ok || err != nil {
		t.Fatalf("an unbound room: %v %v", ok, err)
	}
	if err := th.Patch(ctx, "bbbbbbbb", chat.ThreadPatch{EndMessage: &end}); !errors.Is(err, errNoBinding) {
		t.Fatalf("a patch of an unbound room: %v", err)
	}
	st.rows["cccccccc"] = chat.Thread{Channel: "C03", Thread: "1.0", Room: "cccccccc", Coordination: "child"}
	if got, _, _ := th.Get(ctx, "cccccccc"); got.Coordination {
		t.Fatal("a child's row is not a coordination parent's thread")
	}
}
