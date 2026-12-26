// Package engine runs each file through detect, inspect, clean and verify.
// It owns all file writes, so a format handler cannot damage an original.
package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/messages"
)

var (
	ErrExists   = errors.New("the clean copy exists already, so delete or move it first")
	errNotClean = errors.New("the clean copy still had hidden data, so it was deleted")
)

type Engine struct {
	Handlers []handler.Handler
	Limits   handler.Limits
	Changes  handler.Changes
	InPlace  bool // replace the original
}

// Report is the result for one file.
type Report struct {
	Path     string
	Format   string
	Findings []finding.Finding
	Output   string // the clean copy, when there is one
	Skipped  string // why the engine left the file alone, for example an unknown format
	Err      error
}

// Show lists the hidden data in one file.
func (e *Engine) Show(ctx context.Context, path string) Report {
	r := Report{Path: path}
	f, src, err := open(path)
	if err != nil {
		r.Err = err
		return r
	}
	defer f.Close()
	h := e.detect(src)
	if h == nil {
		r.Skipped = handler.ErrUnsupported.Error()
		return r
	}
	r.Format = h.Name()
	r.Findings, r.Err = e.inspect(ctx, h, src, 0)
	return r
}

// Empty saves a clean copy of one file. After an error there is no output file.
func (e *Engine) Empty(ctx context.Context, path string) Report {
	r := Report{Path: path}
	if e.InPlace {
		// Replace the file that a link points to, not the link.
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			r.Err = err
			return r
		}
		path = real
	}
	f, src, err := open(path)
	if err != nil {
		r.Err = err
		return r
	}
	defer f.Close()
	h := e.detect(src)
	if h == nil {
		r.Skipped = handler.ErrUnsupported.Error()
		return r
	}
	r.Format = h.Name()
	if r.Findings, r.Err = e.inspect(ctx, h, src, 0); r.Err != nil {
		return r
	}
	final := path
	if !e.InPlace {
		final = CleanName(path)
		if _, err := os.Lstat(final); err == nil {
			r.Err = ErrExists
			return r
		}
	}
	tmp, err := e.cleanToTemp(ctx, h, src, filepath.Dir(path))
	if err != nil {
		r.Err = err
		return r
	}
	f.Close() // Windows does not replace an open file
	if r.Err = publish(tmp, path, final, e.InPlace); r.Err != nil {
		os.Remove(tmp)
		return r
	}
	r.Output = final
	if e.InPlace {
		r.Output = r.Path // the name that the user gave
	}
	return r
}

// CleanStream writes a clean copy of src to dst after the verify step passed. The web page uses it.
// dir is where the temporary file goes.
func (e *Engine) CleanStream(ctx context.Context, src handler.Source, dir string, dst io.Writer) error {
	h := e.detect(src)
	if h == nil {
		return handler.ErrUnsupported
	}
	tmp, err := e.cleanToTemp(ctx, h, src, dir)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	f, err := os.Open(tmp)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(dst, f)
	return err
}

// cleanToTemp writes the clean copy to a temporary file in dir and inspects it again.
// It returns the name of the file, or an error and no file.
func (e *Engine) cleanToTemp(ctx context.Context, h handler.Handler, src handler.Source, dir string) (name string, err error) {
	tmp, err := os.CreateTemp(dir, ".pockets-*.tmp")
	if err != nil {
		return "", err
	}
	defer func() {
		tmp.Close()
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()
	if err := e.clean(ctx, h, src, tmp, 0); err != nil {
		return "", err
	}
	info, err := tmp.Stat()
	if err != nil {
		return "", err
	}
	copied := handler.Source{ReaderAt: tmp, Size: info.Size(), Name: src.Name}
	if !detects(h, copied) {
		return "", errNotClean
	}
	left, err := e.inspect(ctx, h, copied, 0)
	if err != nil {
		return "", fmt.Errorf("the clean copy did not pass the check, so it was deleted: %w", err)
	}
	if finding.Leaks(left) {
		return "", fmt.Errorf("%w (%s)", errNotClean, leakIDs(left))
	}
	// The data must be on the disk before the rename can replace an original.
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	return tmp.Name(), nil
}

// publish gives the temporary file its final name. Without replace it never overwrites a file.
func publish(tmp, original, final string, replace bool) error {
	if info, err := os.Stat(original); err == nil {
		if err := os.Chmod(tmp, info.Mode().Perm()); err != nil {
			return err
		}
	}
	if !replace {
		// Rename replaces an existing file, so take the name first. This fails if it is in use.
		f, err := os.OpenFile(final, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			return ErrExists
		} else if err != nil {
			return err
		}
		f.Close()
	}
	if err := os.Rename(tmp, final); err != nil {
		if !replace {
			os.Remove(final)
		}
		return err
	}
	return nil
}

// CleanName turns photo.jpg into photo.clean.jpg.
func CleanName(path string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + ".clean" + ext
}

// IsCleanName reports whether the file looks like the output of an earlier run.
func IsCleanName(path string) bool {
	return strings.HasSuffix(strings.TrimSuffix(path, filepath.Ext(path)), ".clean")
}

func open(path string) (*os.File, handler.Source, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, handler.Source{}, err
	}
	if !info.Mode().IsRegular() { // opening a pipe can wait forever
		return nil, handler.Source{}, errors.New("this is not a normal file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, handler.Source{}, err
	}
	return f, handler.Source{ReaderAt: f, Size: info.Size(), Name: filepath.Base(path)}, nil
}

func (e *Engine) detect(src handler.Source) handler.Handler {
	for _, h := range e.Handlers {
		if detects(h, src) {
			return h
		}
	}
	return nil
}

func detects(h handler.Handler, src handler.Source) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return h.Detect(src)
}

func (e *Engine) inspect(ctx context.Context, h handler.Handler, src handler.Source, depth int) (fs []finding.Finding, err error) {
	defer recoverTo(h, &err)
	fs, err = h.Inspect(ctx, src, e.env(depth))
	for i := range fs {
		if fs[i].Action == finding.Keep && fs[i].Reason == "" {
			fs[i].Reason = messages.Reason(fs[i].ID)
		}
	}
	return fs, err
}

func (e *Engine) clean(ctx context.Context, h handler.Handler, src handler.Source, dst io.Writer, depth int) (err error) {
	defer recoverTo(h, &err)
	w := bufio.NewWriterSize(dst, 256<<10)
	if err := h.Clean(ctx, src, w, e.env(depth)); err != nil {
		return err
	}
	return w.Flush()
}

// recoverTo turns a crash in a handler into an error for this one file. The crash text can
// hold data from the file, so it is not in the error.
func recoverTo(h handler.Handler, err *error) {
	if recover() != nil {
		*err = fmt.Errorf("internal error in the %s handler, please report it", h.Name())
	}
}

func (e *Engine) env(depth int) handler.Env {
	env := handler.Env{Limits: e.Limits, Changes: e.Changes}
	nested := func(src handler.Source) (handler.Handler, error) {
		if depth+1 > e.Limits.Depth {
			return nil, fmt.Errorf("%w: too many files inside files", handler.ErrLimit)
		}
		if h := e.detect(src); h != nil {
			return h, nil
		}
		return nil, handler.ErrUnsupported
	}
	env.InspectNested = func(ctx context.Context, src handler.Source) ([]finding.Finding, error) {
		h, err := nested(src)
		if err != nil {
			return nil, err
		}
		return e.inspect(ctx, h, src, depth+1)
	}
	env.CleanNested = func(ctx context.Context, src handler.Source, dst io.Writer) error {
		h, err := nested(src)
		if err != nil {
			return err
		}
		return e.clean(ctx, h, src, dst, depth+1)
	}
	return env
}

func leakIDs(fs []finding.Finding) string {
	var ids []string
	for _, f := range fs {
		if f.Action == finding.Remove {
			ids = append(ids, f.ID)
		}
	}
	return strings.Join(ids, ", ")
}
