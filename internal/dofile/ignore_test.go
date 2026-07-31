package dofile

import (
	"os"
	"path/filepath"
	"testing"
)

func loadIgnore(t *testing.T, content string) *Ignore {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".doignore"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ig, err := LoadIgnore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return ig
}

func TestIgnoreMissingFile(t *testing.T) {
	ig, err := LoadIgnore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ig.Ignored("anything", false) {
		t.Error("empty matcher must ignore nothing")
	}
}

func TestIgnorePatterns(t *testing.T) {
	ig := loadIgnore(t, `
# comment
*.log
build/
docs/internal/**
!keep.log
/rooted.txt
temp?
`)
	cases := []struct {
		rel   string
		isDir bool
		want  bool
	}{
		{"app.log", false, true},
		{"sub/dir/app.log", false, true},
		{"keep.log", false, false}, // negation wins (last match)
		{"build", true, true},      // dir-only pattern
		{"build", false, false},    // same name as a file: not ignored
		{"docs/internal/a/b.txt", false, true},
		{"docs/other.txt", false, false},
		{"rooted.txt", false, true},
		{"sub/rooted.txt", false, false}, // rooted pattern only matches at top
		{"temp1", false, true},
		{"temp12", false, false},
	}
	for _, tc := range cases {
		if got := ig.Ignored(tc.rel, tc.isDir); got != tc.want {
			t.Errorf("Ignored(%q, dir=%v) = %v, want %v", tc.rel, tc.isDir, got, tc.want)
		}
	}
}
