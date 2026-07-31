package image

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SelfMadeRobot/dothing/internal/dofile"
)

// writeTree creates files under dir from a map of slash-path -> content.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasPrefix(filepath.Base(full), "x-") {
			mode = 0o755
		}
		if err := os.WriteFile(full, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
}

func buildImage(t *testing.T, ctx string, df *dofile.Dofile, gzipped bool) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "img.tar")
	if _, err := Build(ctx, df, out, gzipped); err != nil {
		t.Fatalf("Build: %v", err)
	}
	return out
}

func TestRoundTrip(t *testing.T) {
	for _, gzipped := range []bool{false, true} {
		name := "tar"
		if gzipped {
			name = "tar.gz"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.TempDir()
			files := map[string]string{
				"bin/x-tool":   "#!/bin/sh\necho hi\n",
				"bin/sub/data": "nested",
				"conf/app.tpl": "port=${PORT}",
				"README.md":    "read me",
			}
			writeTree(t, ctx, files)

			df := &dofile.Dofile{
				Name: "app", Version: "2.0",
				Adds: []dofile.AddStep{
					{Sources: []string{"bin/"}, Dest: "bin/", Line: 1},
					{Sources: []string{"conf/app.tpl"}, Dest: "conf/", Line: 2},
					{Sources: []string{"README.md"}, Dest: "docs/readme.md", Line: 3},
				},
			}
			out := buildImage(t, ctx, df, gzipped)

			img, err := Open(out)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			// No stages here, so the image stays readable by older binaries.
			if img.Manifest.Name != "app" || img.Manifest.Version != "2.0" || img.Manifest.FormatVersion != BaseFormatVersion {
				t.Fatalf("manifest = %+v", img.Manifest)
			}

			want := map[string]string{
				"bin/x-tool":     files["bin/x-tool"],
				"bin/sub/data":   files["bin/sub/data"],
				"conf/app.tpl":   files["conf/app.tpl"],
				"docs/readme.md": files["README.md"],
			}
			if len(img.Manifest.Files) != len(want) {
				t.Fatalf("packed files = %+v", img.Manifest.Files)
			}

			dest := t.TempDir()
			if err := img.ExtractAll(dest); err != nil {
				t.Fatalf("ExtractAll: %v", err)
			}
			for p, content := range want {
				got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(p)))
				if err != nil {
					t.Fatalf("extracted %s: %v", p, err)
				}
				if string(got) != content {
					t.Errorf("%s content = %q, want %q", p, got, content)
				}
				sum := sha256.Sum256(got)
				for _, f := range img.Manifest.Files {
					if f.Path == p && f.SHA256 != hex.EncodeToString(sum[:]) {
						t.Errorf("%s: manifest hash mismatch", p)
					}
				}
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(filepath.Join(dest, "bin", "x-tool"))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != 0o755 {
					t.Errorf("x-tool mode = %o, want 755", info.Mode().Perm())
				}
			}
		})
	}
}

func TestBuildGlobAndIgnore(t *testing.T) {
	ctx := t.TempDir()
	writeTree(t, ctx, map[string]string{
		"a.txt":     "a",
		"b.txt":     "b",
		"c.log":     "c",
		"skip/x":    "x",
		".doignore": "*.log\nskip/\n",
	})
	df := &dofile.Dofile{
		Name: "x", Version: "1",
		Adds: []dofile.AddStep{{Sources: []string{"*"}, Dest: "all/", Line: 1}},
	}
	out := buildImage(t, ctx, df, false)
	img, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range img.Manifest.Files {
		got = append(got, f.Path)
	}
	want := "all/.doignore all/a.txt all/b.txt"
	if strings.Join(got, " ") != want {
		t.Fatalf("packed = %v, want %v", got, want)
	}
}

func TestFormatVersionTracksStageUse(t *testing.T) {
	ctx := t.TempDir()
	writeTree(t, ctx, map[string]string{"a.txt": "a"})
	adds := []dofile.AddStep{{Sources: []string{"a.txt"}, Dest: "a.txt", Line: 1}}

	plain := &dofile.Dofile{Name: "x", Version: "1", Adds: adds,
		Steps: []dofile.InstallStep{{Type: dofile.StepCopy, Args: []string{"a.txt", "a.txt"}}}}
	img, err := Open(buildImage(t, ctx, plain, false))
	if err != nil {
		t.Fatal(err)
	}
	if img.Manifest.FormatVersion != BaseFormatVersion {
		t.Errorf("stage-free image = format %d, want %d", img.Manifest.FormatVersion, BaseFormatVersion)
	}

	staged := &dofile.Dofile{Name: "x", Version: "1", Adds: adds,
		Steps: []dofile.InstallStep{
			{Type: dofile.StepStage},
			{Type: dofile.StepSave, Args: []string{"out/", "www/"}},
			{Type: dofile.StepEndStage},
		}}
	img, err = Open(buildImage(t, ctx, staged, false))
	if err != nil {
		t.Fatal(err)
	}
	if img.Manifest.FormatVersion != 2 {
		t.Errorf("staged image = format %d, want 2", img.Manifest.FormatVersion)
	}
}

func TestBuildErrors(t *testing.T) {
	ctx := t.TempDir()
	writeTree(t, ctx, map[string]string{"real.txt": "x"})

	df := &dofile.Dofile{Name: "x", Version: "1",
		Adds: []dofile.AddStep{{Sources: []string{"missing-*"}, Dest: "d/", Line: 7}}}
	_, err := Build(ctx, df, filepath.Join(t.TempDir(), "o.tar"), false)
	if err == nil || !strings.Contains(err.Error(), "line 7") || !strings.Contains(err.Error(), "no files match") {
		t.Fatalf("glob miss error = %v", err)
	}

	if runtime.GOOS != "windows" {
		if err := os.Symlink("real.txt", filepath.Join(ctx, "link.txt")); err != nil {
			t.Fatal(err)
		}
		df = &dofile.Dofile{Name: "x", Version: "1",
			Adds: []dofile.AddStep{{Sources: []string{"link.txt"}, Dest: "d/", Line: 3}}}
		_, err = Build(ctx, df, filepath.Join(t.TempDir(), "o.tar"), false)
		if err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("symlink error = %v", err)
		}
	}
}

// craftImage writes a raw archive with the given manifest and file contents,
// bypassing Build, to exercise verification failure paths.
func craftImage(t *testing.T, m *Manifest, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	mj, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: ManifestName, Mode: 0o644, Size: int64(len(mj)), ModTime: time.Now()}); err != nil {
		t.Fatal(err)
	}
	tw.Write(mj)
	for p, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: FilesPrefix + p, Mode: 0o644, Size: int64(len(content)), ModTime: time.Now()}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(content))
	}
	tw.Close()
	out := filepath.Join(t.TempDir(), "crafted.tar")
	if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTamperedFileFailsVerification(t *testing.T) {
	content := "tampered content"
	sum := sha256.Sum256([]byte("original content"))
	m := &Manifest{FormatVersion: FormatVersion, Name: "x", Version: "1",
		Files: []File{{Path: "a.txt", Mode: 0o644, Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}}}
	img, err := Open(craftImage(t, m, map[string]string{"a.txt": content}))
	if err != nil {
		t.Fatal(err)
	}
	err = img.ExtractAll(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("tamper error = %v", err)
	}
}

func TestFutureFormatVersionRefused(t *testing.T) {
	m := &Manifest{FormatVersion: FormatVersion + 1, Name: "x", Version: "1", Files: []File{}}
	_, err := Open(craftImage(t, m, nil))
	if err == nil || !strings.Contains(err.Error(), "update dothing") {
		t.Fatalf("future version error = %v", err)
	}
}

func TestMaliciousPathsRefused(t *testing.T) {
	for _, p := range []string{"../evil", "/abs", "a/../../b", `a\b`} {
		m := &Manifest{FormatVersion: FormatVersion, Name: "x", Version: "1",
			Files: []File{{Path: p, Mode: 0o644, Size: 1, SHA256: strings.Repeat("0", 64)}}}
		if _, err := Open(craftImage(t, m, nil)); err == nil {
			t.Errorf("path %q was accepted", p)
		}
	}
}

func TestNotAnImage(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.tar")
	if err := os.WriteFile(bad, []byte("this is not a tar archive at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(bad); err == nil {
		t.Fatal("garbage accepted as image")
	}
}
