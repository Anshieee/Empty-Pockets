// Command pockets shows the hidden data in files and saves clean copies.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: pockets <command> [arguments]

commands:
  show <path>...    print what the files reveal
  empty <path>...   save a clean copy of each file, for example photo.clean.jpg
  check <path>...   return exit code 1 if a file leaks data, for CI and Git hooks
  open              start the web page in your browser
  formats           list the supported formats

A path can be a file or a folder.

flags:
  --version         print the version
`

type command func(ctx context.Context, args []string, stdout, stderr io.Writer) int

func main() {
	// Go then frees the memory of one file before it takes much more for the next one. This is a
	// soft limit: a file that needs more still works.
	debug.SetMemoryLimit(48 << 20)
	// Ctrl+C stops the work, and the engine then deletes its temporary files.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func cli(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pockets", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	showVersion := fs.Bool("version", false, "print the version")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, currentVersion())
		return 0
	}
	commands := map[string]command{
		"show":    cmdShow,
		"empty":   cmdEmpty,
		"check":   cmdCheck,
		"open":    cmdOpen,
		"formats": cmdFormats,
	}
	if cmd, ok := commands[fs.Arg(0)]; ok {
		return cmd(ctx, fs.Args()[1:], stdout, stderr)
	}
	fs.Usage()
	return 2
}

// currentVersion prefers the version from the build flags. "go install ...@version" does not
// set them, but Go then stores the version in the binary.
func currentVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}
