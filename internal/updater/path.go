package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// brewCandidateFiles are well-known brew locations in priority order:
// Apple Silicon, Intel, then Linuxbrew.
var brewCandidateFiles = []string{
	"/opt/homebrew/bin/brew",
	"/usr/local/bin/brew",
	"/home/linuxbrew/.linuxbrew/bin/brew",
}

// EnsureBrewOnPath prepends a well-known brew directory to PATH when brew is
// not already found on PATH.
func EnsureBrewOnPath() {
	if _, err := exec.LookPath("brew"); err == nil {
		return
	}
	path := os.Getenv("PATH")
	if updated := augmentPath(path, fileExists); updated != path {
		_ = os.Setenv("PATH", updated)
	}
}

// augmentPath returns path with existing brew candidate directories prepended
// in priority order. It returns path unchanged when brew is already present
// at a PATH entry or no candidate file exists. exists reports whether a file
// exists at a path; it is injected for tests.
func augmentPath(path string, exists func(string) bool) string {
	entries := splitPathList(path)
	if brewFoundOnPath(entries, exists) {
		return path
	}
	prefixes := candidateDirsOnDisk(entries, exists)
	if len(prefixes) == 0 {
		return path
	}
	return strings.Join(append(prefixes, entries...), string(os.PathListSeparator))
}

func splitPathList(path string) []string {
	if path == "" {
		return nil
	}
	return strings.Split(path, string(os.PathListSeparator))
}

func brewFoundOnPath(entries []string, exists func(string) bool) bool {
	for _, entry := range entries {
		if entry != "" && exists(filepath.Join(entry, "brew")) {
			return true
		}
	}
	return false
}

// candidateDirsOnDisk returns the directories of existing brew candidates in
// priority order, skipping directories already present in entries.
func candidateDirsOnDisk(entries []string, exists func(string) bool) []string {
	var dirs []string
	for _, candidate := range brewCandidateFiles {
		dir := filepath.Dir(candidate)
		if !exists(candidate) || containsEntry(entries, dir) {
			continue
		}
		dirs = append(dirs, dir)
	}
	return dirs
}

func containsEntry(entries []string, dir string) bool {
	for _, entry := range entries {
		if entry == dir {
			return true
		}
	}
	return false
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
