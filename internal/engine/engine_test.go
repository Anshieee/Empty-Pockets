package engine_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/engine"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/messages"
	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

var ctx = context.Background()

func newEngine() *engine.Engine {
	return &engine.Engine{Handlers: formats.All, Limits: handler.DefaultLimits}
}

func write(t *testing.T, name string, b []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// wantFiles fails when the folder holds anything else, such as a temporary file.
func wantFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

// Safety rule 3: the original stays.
func TestEmptyKeepsTheOriginal(t *testing.T) {
	original := gen.SecretJPEG(6)
	path := write(t, "photo.jpg", original)
	r := newEngine().Empty(ctx, path)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !bytes.Equal(read(t, path), original) {
		t.Fatal("the original changed")
	}
	if bytes.Contains(read(t, r.Output), []byte(gen.Canary)) {
		t.Fatal("a secret is still in the clean copy")
	}
	wantFiles(t, filepath.Dir(path), "photo.jpg", "photo.clean.jpg")
}

func TestEmptyNeverOverwrites(t *testing.T) {
	path := write(t, "photo.jpg", gen.SecretJPEG(6))
	mine := filepath.Join(filepath.Dir(path), "photo.clean.jpg")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := newEngine().Empty(ctx, path); !errors.Is(r.Err, engine.ErrExists) {
		t.Fatalf("error = %v, want ErrExists", r.Err)
	}
	if string(read(t, mine)) != "mine" {
		t.Fatal("an existing file changed")
	}
	wantFiles(t, filepath.Dir(path), "photo.jpg", "photo.clean.jpg")
}

func TestInPlace(t *testing.T) {
	path := write(t, "photo.jpg", gen.SecretJPEG(6))
	e := newEngine()
	e.InPlace = true
	if r := e.Empty(ctx, path); r.Err != nil || r.Output != path {
		t.Fatalf("output %q, error %v", r.Output, r.Err)
	}
	if bytes.Contains(read(t, path), []byte(gen.Canary)) {
		t.Fatal("a secret is still in the file")
	}
	wantFiles(t, filepath.Dir(path), "photo.jpg")
}

func TestInPlaceKeepsTheOriginalAfterAnError(t *testing.T) {
	damaged := gen.SecretJPEG(6)[:3000]
	path := write(t, "photo.jpg", damaged)
	e := newEngine()
	e.InPlace = true
	if r := e.Empty(ctx, path); !errors.Is(r.Err, handler.ErrDamaged) {
		t.Fatalf("error = %v, want ErrDamaged", r.Err)
	}
	if !bytes.Equal(read(t, path), damaged) {
		t.Fatal("the original changed")
	}
	wantFiles(t, filepath.Dir(path), "photo.jpg")
}

// fake is a handler with a bug: Clean copies everything, writes half and fails, or crashes.
type fake struct {
	clean func(handler.Source, io.Writer) error
}

func (fake) Name() string               { return "Fake" }
func (fake) Detect(handler.Source) bool { return true }
func (fake) Inspect(_ context.Context, src handler.Source, _ handler.Env) ([]finding.Finding, error) {
	b, err := handler.ReadAt(src, 0, int(src.Size))
	if bytes.Contains(b, []byte("secret")) {
		return []finding.Finding{{ID: "fake.secret", Value: "secret", Action: finding.Remove}}, err
	}
	return nil, err
}
func (f fake) Clean(_ context.Context, src handler.Source, dst io.Writer, _ handler.Env) error {
	return f.clean(src, dst)
}

// Safety rule 2: a copy that is not clean is deleted. Safety rule 9: the error has no value.
func TestVerifyDeletesABadCopy(t *testing.T) {
	copyAll := func(src handler.Source, dst io.Writer) error {
		_, err := io.Copy(dst, io.NewSectionReader(src, 0, src.Size))
		return err
	}
	half := func(src handler.Source, dst io.Writer) error {
		io.WriteString(dst, "half")
		return handler.Damaged("at offset 4")
	}
	crash := func(handler.Source, io.Writer) error { panic("secret") }
	for name, f := range map[string]fake{"copies everything": {copyAll}, "stops halfway": {half}, "crashes": {crash}} {
		t.Run(name, func(t *testing.T) {
			path := write(t, "a.txt", []byte("a secret"))
			e := &engine.Engine{Handlers: []handler.Handler{f}}
			r := e.Empty(ctx, path)
			if r.Err == nil || r.Output != "" {
				t.Fatalf("output %q, error %v", r.Output, r.Err)
			}
			if strings.Contains(strings.ReplaceAll(r.Err.Error(), "fake.secret", ""), "secret") {
				t.Fatalf("the error shows the value: %v", r.Err)
			}
			wantFiles(t, filepath.Dir(path), "a.txt")
		})
	}
}

func TestUnsupportedAndMissingFiles(t *testing.T) {
	if r := newEngine().Empty(ctx, write(t, "notes.jpg", []byte("only text"))); r.Skipped == "" || r.Output != "" {
		t.Fatalf("a text file with a .jpg name: %+v", r)
	}
	if r := newEngine().Show(ctx, filepath.Join(t.TempDir(), "gone.jpg")); r.Err == nil {
		t.Fatal("no error for a missing file")
	}
}

func TestDetectReadsTheContent(t *testing.T) {
	if r := newEngine().Show(ctx, write(t, "photo.txt", gen.PlainJPEG())); r.Format != "JPEG" {
		t.Fatalf("format = %q, want JPEG", r.Format)
	}
}

func TestFolder(t *testing.T) {
	dir := t.TempDir()
	names := []string{"a.jpg", "b.jpg", "notes.txt", filepath.Join("sub", "c.jpg")}
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	for _, n := range names {
		b := gen.SecretJPEG(1)
		if n == "notes.txt" {
			b = []byte("text")
		}
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func() (done, skipped int, order []string) {
		engine.Run(ctx, engine.Files([]string{dir}, true), newEngine().Empty, func(r engine.Report) {
			if r.Output != "" {
				done++
			}
			if r.Skipped != "" {
				skipped++
			}
			order = append(order, filepath.Base(r.Path))
		})
		return
	}
	done, skipped, order := run()
	if done != 3 || skipped != 1 || !slices.Equal(order, []string{"a.jpg", "b.jpg", "notes.txt", "c.jpg"}) {
		t.Fatalf("done %d, skipped %d, order %v", done, skipped, order)
	}
	// The second run makes no clean copies of clean copies.
	if done, skipped, _ := run(); done != 0 || skipped != 4 {
		t.Fatalf("second run: done %d, skipped %d", done, skipped)
	}
}

func TestInPlaceFollowsALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need extra rights on Windows")
	}
	path := write(t, "photo.jpg", gen.SecretJPEG(6))
	link := filepath.Join(t.TempDir(), "link.jpg")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	e := newEngine()
	e.InPlace = true
	if r := e.Empty(ctx, link); r.Err != nil {
		t.Fatal(r.Err)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link is now a file")
	}
	if bytes.Contains(read(t, path), []byte(gen.Canary)) {
		t.Fatal("the file behind the link still has a secret")
	}
}

// Safety rule 5, and the texts: every finding has a text, and every kept item has a reason.
func TestEveryFindingHasAText(t *testing.T) {
	for name, b := range gen.Samples() {
		r := newEngine().Show(ctx, write(t, name, b))
		for _, f := range r.Findings {
			if !messages.Has(f.ID) {
				t.Errorf("%s: internal/messages/en.json has no text for %s", name, f.ID)
			}
			if f.Action == finding.Keep && f.Reason == "" {
				t.Errorf("%s: internal/messages/en.json has no %s.reason", name, f.ID)
			}
		}
	}
}

func TestJSON(t *testing.T) {
	b, err := json.Marshal(newEngine().Show(ctx, write(t, "photo.jpg", gen.SecretJPEG(6))))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Format   string
		Leaks    bool
		Findings []struct{ ID, Text, Action string }
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Format != "JPEG" || !got.Leaks || len(got.Findings) == 0 || got.Findings[0].Text == "" {
		t.Fatalf("report = %s", b)
	}
}

// Safety rules 6 and 9, for every format: a cut file gives an error, no output and no value.
func TestCutFiles(t *testing.T) {
	for name, b := range gen.Samples() {
		dir := t.TempDir()
		path := filepath.Join(dir, name)
		e := newEngine()
		e.Changes = handler.AcceptChanges
		for i := 1; i < 40; i++ {
			n := max(16, len(b)*i/40) // every format has its mark in the first 16 bytes
			if bytes.HasSuffix(b, []byte(gen.Canary)) && n > len(b)-40 {
				continue // this cuts only the extra data after the picture
			}
			if err := os.WriteFile(path, b[:n], 0o644); err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(name, ".docx") && n < 64 {
				continue // too short to hold the name of a part
			}
			r := e.Empty(ctx, path)
			if r.Err == nil || r.Output != "" || r.Skipped != "" {
				t.Errorf("%s cut at %d: output %q, skipped %q, error %v", name, n, r.Output, r.Skipped, r.Err)
			} else if strings.Contains(r.Err.Error(), gen.Canary) {
				t.Errorf("%s cut at %d: the error has a value: %v", name, n, r.Err)
			}
			wantFiles(t, dir, name)
		}
	}
}

// Safety rule 10: code makes every test file, so testdata holds only code.
func TestOnlyGeneratedTestFiles(t *testing.T) {
	err := filepath.WalkDir(filepath.Join("..", "..", "testdata"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(path) != ".go" {
			t.Errorf("%s is not Go code. Make this file in testdata/gen and do not commit it.", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
