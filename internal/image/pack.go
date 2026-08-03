package image

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SelfMadeRobot/dothing/internal/dofile"
)

// BuildResult summarizes a successful Build.
type BuildResult struct {
	Output    string
	FileCount int
	TotalSize int64
}

// Build packs the context directory into an image archive at outPath,
// following the ADD steps in df. df must already carry the final name,
// version and variable list (including TARGET).
func Build(ctxDir string, df *dofile.Dofile, outPath string, gzipped bool) (*BuildResult, error) {
	ig, err := dofile.LoadIgnore(ctxDir)
	if err != nil {
		return nil, fmt.Errorf("reading .doignore: %w", err)
	}

	// imgPath (slash-separated) -> source path on disk. A later ADD of the
	// same image path overwrites an earlier one.
	files := map[string]string{}
	for _, add := range df.Adds {
		if err := collectAdd(ctxDir, add, ig, files); err != nil {
			return nil, err
		}
	}

	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	manifest := &Manifest{
		FormatVersion: requiredFormatVersion(df),
		Name:          df.Name,
		Version:       df.Version,
		Description:   df.Description,
		BuiltAt:       time.Now().UTC().Truncate(time.Second),
		Variables:     manifestVariables(df),
		Steps:         manifestSteps(df),
	}
	var total int64
	for _, p := range paths {
		entry, err := hashFile(p, files[p])
		if err != nil {
			return nil, err
		}
		manifest.Files = append(manifest.Files, *entry)
		total += entry.Size
	}
	if manifest.Files == nil {
		manifest.Files = []File{}
	}

	if err := writeArchive(outPath, gzipped, manifest, files); err != nil {
		return nil, err
	}
	return &BuildResult{Output: outPath, FileCount: len(paths), TotalSize: total}, nil
}

// requiredFormatVersion returns the lowest manifest format that can express
// this Dofile, so images that use no newer feature stay readable by older
// dothing binaries.
func requiredFormatVersion(df *dofile.Dofile) int {
	version := BaseFormatVersion
	bump := func(v int) {
		if v > version {
			version = v
		}
	}
	for _, s := range df.Steps {
		switch s.Type {
		case dofile.StepStage, dofile.StepEndStage, dofile.StepSave:
			bump(2)
		case dofile.StepIf, dofile.StepEndIf:
			bump(3)
		}
	}
	for _, v := range df.Variables {
		if v.IsConfirm {
			bump(3)
		}
		// An older binary would ignore the conditions and ask anyway.
		if len(v.Conditions) > 0 {
			bump(4)
		}
	}
	return version
}

func manifestVariables(df *dofile.Dofile) []Variable {
	vars := make([]Variable, 0, len(df.Variables))
	for _, v := range df.Variables {
		vars = append(vars, Variable{
			Name:       v.Name,
			Prompt:     v.Prompt,
			Default:    v.Default,
			HasDefault: v.HasDefault,
			Choices:    v.Choices,
			Target:     v.IsTarget,
			Confirm:    v.IsConfirm,
			Conditions: v.Conditions,
		})
	}
	return vars
}

func manifestSteps(df *dofile.Dofile) []Step {
	steps := make([]Step, 0, len(df.Steps))
	for _, s := range df.Steps {
		steps = append(steps, Step{Type: string(s.Type), Platform: s.Platform, Args: s.Args})
	}
	return steps
}

// collectAdd expands one ADD step (glob sources, recursive directories,
// .doignore filtering) into the files map.
func collectAdd(ctxDir string, add dofile.AddStep, ig *dofile.Ignore, files map[string]string) error {
	errf := func(format string, args ...any) error {
		return fmt.Errorf("ADD (line %d): %s", add.Line, fmt.Sprintf(format, args...))
	}

	dst := strings.TrimPrefix(path.Clean(filepath.ToSlash(add.Dest)), "/")
	dstIsDir := strings.HasSuffix(add.Dest, "/") || dst == "." || len(add.Sources) > 1

	var matches []string
	for _, src := range add.Sources {
		pattern := filepath.Join(ctxDir, filepath.FromSlash(src))
		m, err := filepath.Glob(pattern)
		if err != nil {
			return errf("bad glob pattern %q: %v", src, err)
		}
		if len(m) == 0 {
			return errf("no files match %q in the build context", src)
		}
		matches = append(matches, m...)
	}
	if len(matches) > 1 {
		dstIsDir = true
	}

	for _, m := range matches {
		rel, err := filepath.Rel(ctxDir, m)
		if err != nil || strings.HasPrefix(rel, "..") {
			return errf("source %q is outside the build context", m)
		}
		info, err := os.Lstat(m)
		if err != nil {
			return errf("%v", err)
		}
		relSlash := filepath.ToSlash(rel)
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			return errf("%q is a symlink; symlinks cannot be packed into an image", relSlash)
		case info.IsDir():
			if ig.Ignored(relSlash, true) {
				continue
			}
			if err := collectDir(ctxDir, m, dst, ig, files, errf); err != nil {
				return err
			}
		default:
			if ig.Ignored(relSlash, false) {
				continue
			}
			imgPath := dst
			if dstIsDir {
				imgPath = path.Join(dst, filepath.Base(m))
			}
			imgPath = strings.TrimPrefix(path.Clean(imgPath), "/")
			if err := validatePath(imgPath); err != nil {
				return errf("%v", err)
			}
			files[imgPath] = m
		}
	}
	return nil
}

// collectDir packs the contents of dir under dst (Docker-style: `ADD bin/ bin/`
// puts bin's contents under bin/ in the image).
func collectDir(ctxDir, dir, dst string, ig *dofile.Ignore, files map[string]string, errf func(string, ...any) error) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return errf("%v", err)
		}
		ctxRel, _ := filepath.Rel(ctxDir, p)
		ctxRelSlash := filepath.ToSlash(ctxRel)
		if d.IsDir() {
			if p != dir && ig.Ignored(ctxRelSlash, true) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errf("%q is a symlink; symlinks cannot be packed into an image", ctxRelSlash)
		}
		if ig.Ignored(ctxRelSlash, false) {
			return nil
		}
		inDir, _ := filepath.Rel(dir, p)
		imgPath := strings.TrimPrefix(path.Clean(path.Join(dst, filepath.ToSlash(inDir))), "/")
		if err := validatePath(imgPath); err != nil {
			return errf("%v", err)
		}
		files[imgPath] = p
		return nil
	})
}

func hashFile(imgPath, src string) (*File, error) {
	f, err := os.Open(src)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", src, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", src, err)
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return nil, fmt.Errorf("hashing %s: %w", src, err)
	}
	return &File{
		Path:   imgPath,
		Mode:   uint32(info.Mode().Perm()),
		Size:   n,
		SHA256: hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func writeArchive(outPath string, gzipped bool, manifest *Manifest, files map[string]string) (err error) {
	out, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("creating %s: %w", outPath, err)
	}
	defer func() {
		if cerr := out.Close(); cerr != nil && err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(outPath)
		}
	}()

	var w io.Writer = out
	var gz *gzip.Writer
	if gzipped {
		gz = gzip.NewWriter(out)
		w = gz
	}
	tw := tar.NewWriter(w)

	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{
		Name:    ManifestName,
		Mode:    0o644,
		Size:    int64(len(manifestJSON)),
		ModTime: manifest.BuiltAt,
	}); err != nil {
		return err
	}
	if _, err := tw.Write(manifestJSON); err != nil {
		return err
	}

	for _, entry := range manifest.Files {
		if err := writeFileEntry(tw, entry, files[entry.Path], manifest.BuiltAt); err != nil {
			return err
		}
	}

	if err := tw.Close(); err != nil {
		return err
	}
	if gz != nil {
		return gz.Close()
	}
	return nil
}

func writeFileEntry(tw *tar.Writer, entry File, src string, modTime time.Time) error {
	f, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("reading %s: %w", src, err)
	}
	defer f.Close()
	if err := tw.WriteHeader(&tar.Header{
		Name:    FilesPrefix + entry.Path,
		Mode:    int64(entry.Mode),
		Size:    entry.Size,
		ModTime: modTime,
	}); err != nil {
		return err
	}
	if _, err := io.Copy(tw, f); err != nil {
		return fmt.Errorf("packing %s: %w", entry.Path, err)
	}
	return nil
}
