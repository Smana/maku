// SPDX-License-Identifier: Apache-2.0

package meter

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Smana/maku/internal/runwatch"
)

func TestVLReadsSubstrateSubjects(t *testing.T) {
	sub := runwatch.Kind{SubjectMode: runwatch.SubjectModeSubstrate}.WithDefaults()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w,
			`{"log.x_ar_agent":"actor/maku-public/run-abcdefgh","hits":"2"}`+"\n"+
				`{"log.x_ar_agent":"actor/maku-internal/run-bbbbbbbb","hits":"1"}`+"\n"+
				`{"log.x_ar_agent":"worker-for-actor/maku-public/run-cccccccc","hits":"5"}`+"\n"+
				`{"log.x_ar_agent":"system:serviceaccount:agents:run-dddddddd","hits":"3"}`+"\n")
	}))
	t.Cleanup(srv.Close)
	got, err := VL{Kind: sub, URL: srv.URL, Query: "q", HC: srv.Client()}.RecentlyThrottled(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"abcdefgh": true, "bbbbbbbb": true}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
