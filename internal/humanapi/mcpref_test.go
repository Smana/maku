// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"fmt"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/fanout"
)

func TestResolveTaskRef(t *testing.T) {
	r1 := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: "aaaaaaaa", Namespace: namespace},
		Spec:       v1alpha1.RoomSpec{Owner: "human:dev", Driver: "system:factory", Repository: "Smana/maku", DataClass: "public"},
		Status: v1alpha1.RoomStatus{
			Phase: "Active", Driver: "system:factory",
			Task: &v1alpha1.TaskStatus{Issue: 42, PR: 7, IssueTitle: "Fix the dead link", Phase: "Active"},
		},
	}
	r2 := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: "bbbbbbbb", Namespace: namespace},
		Spec:       v1alpha1.RoomSpec{Owner: "human:dev", Driver: "system:factory", Repository: "Smana/maku", DataClass: "public"},
		Status: v1alpha1.RoomStatus{
			Phase: "Active", Driver: "system:factory",
			Task: &v1alpha1.TaskStatus{Issue: 99, PR: 42, IssueTitle: "Update README", Phase: "Active"},
		},
	}
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) {
		sc := runtime.NewScheme()
		if err := v1alpha1.AddToScheme(sc); err != nil {
			t.Fatal(err)
		}
		s.Rooms = fake.NewClientBuilder().WithScheme(sc).WithObjects(r1, r2).Build()
	})
	h := viaRoomctl("dev")

	for name, c := range map[string]struct {
		ref      string
		wantRoom string
		wantErr  string
	}{
		"room id passes":            {"aaaaaaaa", "aaaaaaaa", ""},
		"issue number with hash":    {"#42", "aaaaaaaa", ""},
		"PR number":                 {"PR #42", "bbbbbbbb", ""},
		"unique bare number":        {"99", "bbbbbbbb", ""},
		"unique title fragment":     {"dead link", "aaaaaaaa", ""},
		"ambiguous bare number":     {"42", "", "task_ambiguous"},
		"unknown issue reference":   {"#777", "", "task_not_found"},
		"short non-ref is rejected": {"ab", "", "invalid_arguments"},
	} {
		t.Run(name, func(t *testing.T) {
			_, out := rpc(t, e, h, "tools/call", map[string]any{
				"name":      "task",
				"arguments": map[string]any{"task": c.ref},
			})
			res, _ := out["result"].(map[string]any)
			if c.wantErr != "" {
				if res["isError"] != true || !strings.Contains(fmt.Sprint(res), c.wantErr) {
					t.Fatalf("got %v, want tool error %q", out, c.wantErr)
				}
				return
			}
			if res["isError"] == true {
				t.Fatalf("unexpected error: %v", out)
			}
			sc, _ := res["structuredContent"].(map[string]any)
			if sc["room"] != c.wantRoom {
				t.Fatalf("room = %v, want %q", sc["room"], c.wantRoom)
			}
		})
	}
}
