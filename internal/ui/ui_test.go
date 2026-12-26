package ui

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/engine"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

const token = "test-token"

type server struct {
	t         *testing.T
	base, dir string
	quits     chan bool
}

func start(t *testing.T) *server {
	t.Helper()
	l, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, base: "http://" + l.Addr().String(), dir: t.TempDir(), quits: make(chan bool, 1)}
	srv := NewServer(l, engine.Engine{Handlers: formats.All, Limits: handler.DefaultLimits}, s.dir, token, func() { s.quits <- true })
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return s
}

// send makes a request like the page does. change can then break one part of it.
func (s *server) send(method, path string, body []byte, change func(*http.Request)) (int, string, http.Header) {
	s.t.Helper()
	req, err := http.NewRequest(method, s.base+path, bytes.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("X-Pockets-Token", token)
	req.Header.Set("Origin", s.base)
	if change != nil {
		change(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return res.StatusCode, string(b), res.Header
}

// wantNoFiles fails when a private file is still in the temporary folder.
func (s *server) wantNoFiles() {
	s.t.Helper()
	if entries, _ := os.ReadDir(s.dir); len(entries) != 0 {
		s.t.Errorf("%d files are left in the temporary folder", len(entries))
	}
}

// Safety rule 8: only 127.0.0.1, only known Host headers, and a session token.
func TestSecurityChecks(t *testing.T) {
	l, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	if ip := l.Addr().(*net.TCPAddr).IP; !ip.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("listens on %v", ip)
	}
	l.Close()

	s := start(t)
	tests := map[string]struct {
		method, path string
		change       func(*http.Request)
		want         int
	}{
		"other host for the page": {"GET", "/", func(r *http.Request) { r.Host = "evil.example" }, 421},
		"other host for the API":  {"POST", "/api/show?name=a", func(r *http.Request) { r.Host = "evil.example:80" }, 421},
		"no token":                {"POST", "/api/show?name=a", func(r *http.Request) { r.Header.Del("X-Pockets-Token") }, 401},
		"wrong token":             {"POST", "/api/empty?name=a", func(r *http.Request) { r.Header.Set("X-Pockets-Token", "x") }, 401},
		"quit without a token":    {"POST", "/api/quit", func(r *http.Request) { r.Header.Del("X-Pockets-Token") }, 401},
		"other website":           {"POST", "/api/show?name=a", func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, 403},
		"no origin":               {"POST", "/api/show?name=a", func(r *http.Request) { r.Header.Del("Origin") }, 403},
		"the page without token":  {"GET", "/", func(r *http.Request) { r.Header.Del("X-Pockets-Token") }, 200},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if code, body, _ := s.send(tt.method, tt.path, nil, tt.change); code != tt.want {
				t.Fatalf("status %d, want %d, body %s", code, tt.want, body)
			}
		})
	}
	if _, _, h := s.send("GET", "/", nil, nil); !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Error("another website can put the page in a frame")
	}
}

func TestShowAndEmpty(t *testing.T) {
	s := start(t)
	code, body, _ := s.send("POST", "/api/show?name=my+photo.jpg", gen.SecretJPEG(6), nil)
	var report struct {
		File     string
		Leaks    bool
		Findings []struct{ Text string }
	}
	if err := json.Unmarshal([]byte(body), &report); code != 200 || err != nil {
		t.Fatalf("status %d, %v, body %s", code, err, body)
	}
	if report.File != "my photo.jpg" || !report.Leaks || report.Findings[0].Text == "" {
		t.Fatalf("report = %s", body)
	}
	code, body, h := s.send("POST", "/api/empty?name=my+photo.jpg", gen.SecretJPEG(6), nil)
	if code != 200 || strings.Contains(body, gen.Canary) || !strings.HasPrefix(body, "\xFF\xD8") {
		t.Fatalf("status %d, %d bytes", code, len(body))
	}
	if h.Get("X-Pockets-Name") != "my%20photo.clean.jpg" {
		t.Errorf("name = %q", h.Get("X-Pockets-Name"))
	}
	s.wantNoFiles()
}

func TestChangesAndErrors(t *testing.T) {
	s := start(t)
	if code, _, _ := s.send("POST", "/api/empty?name=a.docx", gen.ChangedDOCX(), nil); code != 409 {
		t.Errorf("tracked changes: status %d, want 409", code)
	}
	if code, body, _ := s.send("POST", "/api/empty?name=a.docx&changes=accept", gen.ChangedDOCX(), nil); code != 200 || body[:2] != "PK" {
		t.Errorf("accept: status %d", code)
	}
	if code, _, _ := s.send("POST", "/api/empty?name=a.docx&changes=maybe", gen.ChangedDOCX(), nil); code != 400 {
		t.Errorf("unknown choice: status %d, want 400", code)
	}
	if code, body, _ := s.send("POST", "/api/empty?name=a.jpg", gen.SecretJPEG(6)[:3000], nil); code != 422 || !strings.Contains(body, "damaged") {
		t.Errorf("damaged file: status %d, body %s", code, body)
	}
	s.wantNoFiles()
}

func TestQuit(t *testing.T) {
	s := start(t)
	if code, _, _ := s.send("POST", "/api/quit", nil, nil); code != 204 || !<-s.quits {
		t.Fatalf("status %d", code)
	}
}
