// SPDX-License-Identifier: Apache-2.0

package app

import (
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/intake"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/httpx"
)

// The issue intake gets the broker's start record whole.
func TestTheIntakeGetsTheStartRecordWhole(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"handoff":"h1","repository":"smana/maku","issue":512,"sub":"zsub1","labels":["factory/ready"],"stepUpShown":true,"startedAt":"2026-11-25T09:00:00Z"}`)
	}))
	t.Cleanup(srv.Close)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("t1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	broker, err := rooms.New(srv.URL, token, httpx.New(5*time.Second, roots), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := intake.HandoffStart{Handoff: "h1", Repository: "smana/maku", Issue: 512, Sub: "zsub1", Labels: []string{"factory/ready"},
		StepUpShown: true, StartedAt: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)}
	if got, found, err := handoffStarts(broker)(t.Context(), "smana/maku", 512); err != nil || !found || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v %v, want %+v", got, found, err, want)
	}
}
