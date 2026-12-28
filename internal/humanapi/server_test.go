// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Smana/maku/internal/fanout"
)

// The Skills tab is on a repository's page, which an install without policies still serves; an old
// Learning address still opens the UI, which redirects it.
func TestARepositorysPageIsAlwaysServed(t *testing.T) {
	index := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html>rooms</html>")}}
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.UI = index
	})
	for _, path := range []string{"/learning", "/policies", "/policies/acme/web"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		e.srv.Routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
	}
}

func TestStaticAssetsCachingAndGzip(t *testing.T) {
	jsBody := "console.log('maku-static-asset-payload');\n" + strings.Repeat("/* pad */", 64)
	htmlBody := "<!doctype html><html><body>maku</body></html>"
	uiFS := fstest.MapFS{
		"index.html":              &fstest.MapFile{Data: []byte(htmlBody)},
		"assets/app.js":           &fstest.MapFile{Data: []byte(jsBody)},
		"assets/app.css":          &fstest.MapFile{Data: []byte("body { color: #111; }")},
		"assets/fonts/face.woff2": &fstest.MapFile{Data: []byte("wOF2fontbytes")},
	}
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.UI = uiFS
	})
	handler := e.srv.Routes()

	t.Run("asset gzip, ETag, Cache-Control, and 304", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/assets/app.js", nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET /assets/app.js = %d, want 200", rec.Code)
		}
		etag := rec.Header().Get("ETag")
		if etag == "" {
			t.Fatal("missing ETag on /assets/app.js")
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=60, stale-while-revalidate=300" {
			t.Fatalf("Cache-Control = %q", got)
		}
		if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Fatalf("Vary = %q, want Accept-Encoding", got)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/javascript") {
			t.Fatalf("Content-Type = %q, want text/javascript", got)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != csp {
			t.Fatalf("CSP = %q, want %q", got, csp)
		}
		zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("gzip.NewReader: %v", err)
		}
		decoded, err := io.ReadAll(zr)
		_ = zr.Close()
		if err != nil || string(decoded) != jsBody {
			t.Fatalf("decoded body = %q (err=%v), want %q", decoded, err, jsBody)
		}

		// Conditional request returns 304 Not Modified with empty body.
		req304 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/assets/app.js", nil)
		req304.Header.Set("If-None-Match", etag)
		rec304 := httptest.NewRecorder()
		handler.ServeHTTP(rec304, req304)
		if rec304.Code != http.StatusNotModified {
			t.Fatalf("If-None-Match GET /assets/app.js = %d, want 304", rec304.Code)
		}
		if rec304.Body.Len() != 0 {
			t.Fatalf("304 body not empty: %d bytes", rec304.Body.Len())
		}
		if rec304.Header().Get("ETag") != etag {
			t.Fatalf("304 ETag = %q, want %q", rec304.Header().Get("ETag"), etag)
		}
	})

	t.Run("asset raw fallback without gzip and non-compressible font", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/assets/app.js", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /assets/app.js (raw) = %d, want 200", rec.Code)
		}
		if enc := rec.Header().Get("Content-Encoding"); enc != "" {
			t.Fatalf("unexpected Content-Encoding = %q without Accept-Encoding", enc)
		}
		if rec.Body.String() != jsBody {
			t.Fatalf("raw body mismatch")
		}

		reqFont := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/assets/fonts/face.woff2", nil)
		reqFont.Header.Set("Accept-Encoding", "gzip")
		recFont := httptest.NewRecorder()
		handler.ServeHTTP(recFont, reqFont)
		if recFont.Code != http.StatusOK {
			t.Fatalf("GET woff2 = %d, want 200", recFont.Code)
		}
		if enc := recFont.Header().Get("Content-Encoding"); enc != "" {
			t.Fatalf("woff2 should not be gzipped, got %q", enc)
		}
		if recFont.Body.String() != "wOF2fontbytes" {
			t.Fatalf("woff2 body = %q", recFont.Body.String())
		}
	})

	t.Run("index.html no-cache, ETag, 304, and security headers", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET / = %d, want 200", rec.Code)
		}
		etag := rec.Header().Get("ETag")
		if etag == "" {
			t.Fatal("missing ETag on /")
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("index Cache-Control = %q, want no-cache", got)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != csp {
			t.Fatalf("index CSP = %q", got)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("index X-Content-Type-Options = %q", got)
		}
		if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("index Referrer-Policy = %q", got)
		}

		req304 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		req304.Header.Set("If-None-Match", etag)
		rec304 := httptest.NewRecorder()
		handler.ServeHTTP(rec304, req304)
		if rec304.Code != http.StatusNotModified {
			t.Fatalf("If-None-Match GET / = %d, want 304", rec304.Code)
		}
		if rec304.Header().Get("Content-Security-Policy") != csp {
			t.Fatalf("304 index CSP = %q", rec304.Header().Get("Content-Security-Policy"))
		}
		if rec304.Body.Len() != 0 {
			t.Fatalf("304 index body not empty")
		}
	})
}
