package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// get serves path and returns the status, headers and body.
func get(t *testing.T, h http.Handler, path string) (int, http.Header, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Header(), rec.Body.String()
}

func TestNotBuiltServesNote(t *testing.T) {
	h := Handler(fstest.MapFS{".gitkeep": {}})
	code, _, body := get(t, h, "/")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "frontend isn't built") {
		t.Error("missing not-built note")
	}
}

func TestBuiltFrontend(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":        {Data: []byte("<html>app</html>")},
		"assets/app-123.js": {Data: []byte("console.log(1)")},
		"favicon.svg":       {Data: []byte("<svg/>")},
	}
	h := Handler(fsys)

	for _, tc := range []struct {
		name, path, wantBody, wantCache string
	}{
		{"root serves index", "/", "<html>app</html>", "no-cache"},
		{"client route falls back to index", "/play/payments", "<html>app</html>", "no-cache"},
		{"asset is served immutable", "/assets/app-123.js", "console.log(1)", "public, max-age=31536000, immutable"},
		{"other file is served", "/favicon.svg", "<svg/>", ""},
		{"missing asset falls back to index", "/assets/missing.js", "<html>app</html>", "no-cache"},
		{"traversal stays inside", "/../../etc/passwd", "<html>app</html>", "no-cache"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, header, body := get(t, h, tc.path)
			if code != http.StatusOK {
				t.Fatalf("status = %d", code)
			}
			if body != tc.wantBody {
				t.Errorf("body = %q, want %q", body, tc.wantBody)
			}
			if got := header.Get("Cache-Control"); got != tc.wantCache {
				t.Errorf("Cache-Control = %q, want %q", got, tc.wantCache)
			}
		})
	}
}

func TestEmbeddedIsReadable(t *testing.T) {
	// The embed always contains dist/.gitkeep; this guards the //go:embed path.
	if Embedded() == nil {
		t.Fatal("Embedded() = nil")
	}
}
