package engine

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/finding"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/messages"
)

// Item is one file to work on, or a path that the engine could not read.
type Item struct {
	Path    string
	Skipped string
	Err     error
}

// Files lists every file under the given paths. It does not follow links inside a folder.
// With skipClean, it skips the clean copies of an earlier run.
func Files(roots []string, skipClean bool) []Item {
	var items []Item
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			items = append(items, Item{Path: root, Err: err})
			continue
		}
		if !info.IsDir() {
			items = append(items, Item{Path: root})
			continue
		}
		start := root
		if real, err := filepath.EvalSymlinks(root); err == nil {
			start = real // WalkDir does not enter a link
		}
		filepath.WalkDir(start, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				items = append(items, Item{Path: path, Err: err})
			case d.IsDir():
			case !d.Type().IsRegular():
				items = append(items, Item{Path: path, Skipped: "this is a link or a special file"})
			case skipClean && IsCleanName(path):
				items = append(items, Item{Path: path, Skipped: "this is a clean copy"})
			default:
				items = append(items, Item{Path: path})
			}
			return nil
		})
	}
	return items
}

// Run calls do for each item, with one worker for each CPU core. It calls each with the
// reports in the order of the items.
func Run(ctx context.Context, items []Item, do func(context.Context, string) Report, each func(Report)) {
	type job struct {
		item Item
		out  chan Report
	}
	workers := runtime.NumCPU()
	jobs := make(chan job)
	order := make(chan chan Report, 4*workers) // the limit keeps a slow reader from filling the memory
	for range workers {
		go func() {
			for j := range jobs {
				switch {
				case j.item.Err != nil || j.item.Skipped != "":
					j.out <- Report{Path: j.item.Path, Err: j.item.Err, Skipped: j.item.Skipped}
				case ctx.Err() != nil:
					j.out <- Report{Path: j.item.Path, Err: ctx.Err()}
				default:
					j.out <- do(ctx, j.item.Path)
				}
			}
		}()
	}
	go func() {
		for _, it := range items {
			out := make(chan Report, 1)
			order <- out
			jobs <- job{it, out}
		}
		close(jobs)
		close(order)
	}()
	for out := range order {
		each(<-out)
	}
}

// MarshalJSON gives the form that scripts and the web page read.
func (r Report) MarshalJSON() ([]byte, error) {
	type item struct {
		finding.Finding
		Text string `json:"text"`
	}
	out := struct {
		File     string `json:"file"`
		Format   string `json:"format,omitempty"`
		Leaks    bool   `json:"leaks"`
		Findings []item `json:"findings"`
		Skipped  string `json:"skipped,omitempty"`
		Error    string `json:"error,omitempty"`
	}{File: r.Path, Format: r.Format, Leaks: finding.Leaks(r.Findings), Findings: []item{}, Skipped: r.Skipped}
	for _, f := range r.Findings {
		out.Findings = append(out.Findings, item{f, messages.Text(f.ID)})
	}
	if r.Err != nil {
		out.Error = r.Err.Error()
	}
	return json.Marshal(out)
}
