package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/mfenderov/update-all/v2/internal/tui"
	"github.com/mfenderov/update-all/v2/internal/updater"
	"golang.org/x/term"
)

// version is injected at build time with -X main.version=<tag>.
var version = "dev"

// effectiveVersion returns v when it names a real build version; otherwise it
// falls back to the Go build info main module version, then "dev".
func effectiveVersion(v string) string {
	if v != "" && v != "dev" {
		return v
	}
	info, ok := debug.ReadBuildInfo()
	if ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// currentVersion returns the effective version to show in headers and metadata.
func currentVersion() string {
	return effectiveVersion(version)
}

func main() {
	if len(os.Args) > 1 {
		os.Exit(runCommand(os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(runBare())
}

// runBare runs bare update-all: TUI on a usable terminal, plain mode
// otherwise. Config failures print to stderr and return exit code 2.
func runBare() int {
	updater.EnsureBrewOnPath()
	store, err := updater.OpenStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "update-all: %v\n", err)
		return 2
	}
	sections, err := store.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "update-all: %v\n", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if isTerminalMode(os.Stdin, os.Stdout) {
		code, err := tui.Run(tui.Options{Version: currentVersion(), Sections: sections, Context: ctx, Store: store})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return code
	}
	return runPlain(ctx, currentVersion(), sections, os.Stdout)
}

// isTerminalMode reports whether both streams are terminals and TERM names a
// usable terminal type.
func isTerminalMode(stdin, stdout *os.File) bool {
	if stdin == nil || stdout == nil {
		return false
	}
	if !term.IsTerminal(int(stdin.Fd())) || !term.IsTerminal(int(stdout.Fd())) {
		return false
	}
	termName := os.Getenv("TERM")
	return termName != "" && termName != "dumb"
}
