package updater

import "testing"

func TestAugmentPath(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		existing map[string]bool
		want     string
	}{
		{
			name:     "brew already on PATH unchanged",
			path:     "/usr/bin:/bin",
			existing: map[string]bool{"/usr/bin/brew": true, "/opt/homebrew/bin/brew": true},
			want:     "/usr/bin:/bin",
		},
		{
			name:     "apple silicon prepended",
			path:     "/usr/bin:/bin",
			existing: map[string]bool{"/opt/homebrew/bin/brew": true},
			want:     "/opt/homebrew/bin:/usr/bin:/bin",
		},
		{
			name:     "intel fallback",
			path:     "/usr/bin:/bin",
			existing: map[string]bool{"/usr/local/bin/brew": true},
			want:     "/usr/local/bin:/usr/bin:/bin",
		},
		{
			name:     "linuxbrew",
			path:     "/usr/bin:/bin",
			existing: map[string]bool{"/home/linuxbrew/.linuxbrew/bin/brew": true},
			want:     "/home/linuxbrew/.linuxbrew/bin:/usr/bin:/bin",
		},
		{
			name:     "several candidates keep priority order",
			path:     "/usr/bin",
			existing: map[string]bool{"/opt/homebrew/bin/brew": true, "/usr/local/bin/brew": true, "/home/linuxbrew/.linuxbrew/bin/brew": true},
			want:     "/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin:/usr/bin",
		},
		{
			name:     "none exists unchanged",
			path:     "/usr/bin:/bin",
			existing: map[string]bool{},
			want:     "/usr/bin:/bin",
		},
		{
			name:     "candidate dir already in PATH not duplicated",
			path:     "/usr/local/bin:/usr/bin",
			existing: map[string]bool{"/usr/local/bin/brew": true},
			want:     "/usr/local/bin:/usr/bin",
		},
		{
			name:     "empty PATH gets candidate only",
			path:     "",
			existing: map[string]bool{"/opt/homebrew/bin/brew": true},
			want:     "/opt/homebrew/bin",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			exists := func(path string) bool { return tc.existing[path] }
			if got := augmentPath(tc.path, exists); got != tc.want {
				t.Fatalf("augmentPath(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}
}
