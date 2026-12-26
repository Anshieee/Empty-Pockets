package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/The-Pulse-Engine/Empty-Pockets/internal/ui"
)

func cmdOpen(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.SetOutput(stderr)
	port := fs.Int("port", 0, "port on 127.0.0.1 (0 takes a free port)")
	noBrowser := fs.Bool("no-browser", false, "print the link and do not start the browser")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if fs.NArg() != 0 || *port < 0 || *port > 65535 {
		fs.Usage()
		return 2
	}

	fail := func(err error) int {
		fmt.Fprintln(stderr, "pockets:", err)
		return 1
	}
	// Only this user can read the folder. It is deleted when the page stops.
	dir, err := os.MkdirTemp("", "pockets-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(dir)
	l, err := ui.Listen(*port)
	if err != nil {
		return fail(err)
	}
	ctx, quit := context.WithCancel(ctx) // the Quit button works like Ctrl+C
	defer quit()
	token := rand.Text()
	srv := ui.NewServer(l, *newEngine(), dir, token, quit)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(l) }()

	link := fmt.Sprintf("http://%s/?token=%s", l.Addr(), token)
	fmt.Fprintf(stdout, "Empty Pockets runs at %s\nPress Ctrl+C to stop.\n", link)
	if !*noBrowser {
		if err := openBrowser(link); err != nil {
			fmt.Fprintln(stderr, "pockets: the browser did not start, so open the link yourself")
		}
	}
	select {
	case err := <-errc:
		return fail(err)
	case <-ctx.Done():
	}
	wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(wait); err != nil && !errors.Is(err, http.ErrServerClosed) {
		srv.Close()
	}
	return 0
}

func openBrowser(link string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", link).Start()
	case "darwin":
		return exec.Command("open", link).Start()
	}
	return exec.Command("xdg-open", link).Start()
}
