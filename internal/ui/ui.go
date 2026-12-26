// Package ui serves the web page and its small API on 127.0.0.1. It calls the same engine as the
// command line.
package ui

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/engine"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/web"
)

// maxUpload is the largest file that the page takes.
const maxUpload = 4 << 30

// Listen opens the port on 127.0.0.1 only, never on all interfaces. Port 0 takes a free port.
func Listen(port int) (net.Listener, error) {
	return net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

// NewServer returns the server for l. Files that the page sends are stored in dir while the
// server works on them. token is the session token, and quit stops the server.
func NewServer(l net.Listener, e engine.Engine, dir, token string, quit func()) *http.Server {
	port := l.Addr().(*net.TCPAddr).Port
	return &http.Server{
		Handler:           guard(port, token, routes(e, dir, quit)),
		ReadHeaderTimeout: 10 * time.Second,
	}
}

// guard runs all security checks before any route.
func guard(port int, token string, next http.Handler) http.Handler {
	hosts := []string{fmt.Sprintf("127.0.0.1:%d", port), fmt.Sprintf("localhost:%d", port)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		// A website can point its own name at 127.0.0.1 (DNS rebinding). The browser then sends that name as Host.
		host := strings.ToLower(r.Host)
		if host != hosts[0] && host != hosts[1] {
			http.Error(w, "pockets: unknown Host", http.StatusMisdirectedRequest)
			return
		}
		// The page and its files hold no secret. Everything else needs the token and must come from the page.
		if r.Method != http.MethodGet || strings.HasPrefix(r.URL.Path, "/api/") {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Pockets-Token")), []byte(token)) != 1 {
				http.Error(w, "pockets: wrong session token, run pockets open again", http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Origin") != "http://"+host {
				http.Error(w, "pockets: the request must come from the Empty Pockets page", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func routes(e engine.Engine, dir string, quit func()) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web.Files))
	mux.HandleFunc("POST /api/show", func(w http.ResponseWriter, r *http.Request) {
		path, err := upload(w, r, dir)
		if err != nil {
			fail(w, err)
			return
		}
		defer os.Remove(path)
		report := e.Show(r.Context(), path)
		report.Path = r.URL.Query().Get("name")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(report)
	})
	mux.HandleFunc("POST /api/empty", func(w http.ResponseWriter, r *http.Request) {
		e := e // the choice counts for this request only
		switch c := handler.Changes(r.URL.Query().Get("changes")); c {
		case handler.AskChanges, handler.AcceptChanges, handler.RejectChanges:
			e.Changes = c
		default:
			http.Error(w, "pockets: unknown choice for the tracked changes", http.StatusBadRequest)
			return
		}
		path, err := upload(w, r, dir)
		if err != nil {
			fail(w, err)
			return
		}
		defer os.Remove(path)
		f, err := os.Open(path)
		if err != nil {
			fail(w, err)
			return
		}
		defer f.Close() // before the Remove above, because Windows keeps open files
		info, err := f.Stat()
		if err != nil {
			fail(w, err)
			return
		}
		name := r.URL.Query().Get("name")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Pockets-Name", url.PathEscape(engine.CleanName(name)))
		// CleanStream sends nothing until the clean copy passed the verify step.
		if err := e.CleanStream(r.Context(), handler.Source{ReaderAt: f, Size: info.Size(), Name: name}, dir, w); err != nil {
			fail(w, err)
		}
	})
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		quit()
	})
	return mux
}

// upload stores the request body in dir. The caller deletes the file.
func upload(w http.ResponseWriter, r *http.Request, dir string) (string, error) {
	f, err := os.CreateTemp(dir, "upload-*")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, maxUpload))
	if err := errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func fail(w http.ResponseWriter, err error) {
	code := http.StatusUnprocessableEntity
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, handler.ErrChanges):
		code = http.StatusConflict // the page then asks the user
	case errors.As(err, &tooBig):
		code = http.StatusRequestEntityTooLarge
	}
	w.Header().Del("X-Pockets-Name")
	http.Error(w, "pockets: "+err.Error(), code)
}
