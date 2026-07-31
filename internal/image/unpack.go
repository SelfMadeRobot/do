package image

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Image is an opened image archive: the parsed manifest plus the archive
// path for later extraction passes.
type Image struct {
	Path     string
	Manifest *Manifest
}

// Open reads and validates the manifest of the image archive at path.
// Gzip compression is detected from content, not the file extension.
func Open(path string) (*Image, error) {
	tr, closer, err := openArchive(path)
	if err != nil {
		return nil, err
	}
	defer closer.Close()

	var manifest *Manifest
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s is not a valid dothing image: %v", path, err)
		}
		if hdr.Name == ManifestName {
			manifest = &Manifest{}
			if err := json.NewDecoder(tr).Decode(manifest); err != nil {
				return nil, fmt.Errorf("%s has a corrupt manifest: %v", path, err)
			}
			break
		}
	}
	if manifest == nil {
		return nil, fmt.Errorf("%s is not a dothing image (no %s found)", path, ManifestName)
	}
	if manifest.FormatVersion > FormatVersion {
		return nil, fmt.Errorf("%s uses image format version %d, but this dothing binary only understands up to version %d — please update dothing",
			path, manifest.FormatVersion, FormatVersion)
	}
	for _, f := range manifest.Files {
		if err := validatePath(f.Path); err != nil {
			return nil, fmt.Errorf("%s has a corrupt manifest: %v", path, err)
		}
	}
	return &Image{Path: path, Manifest: manifest}, nil
}

// ExtractAll unpacks the image's file tree into dest, verifying each file's
// size and sha256 against the manifest. It fails on any mismatch, on files
// missing from the archive, and on archive entries not listed in the manifest.
func (img *Image) ExtractAll(dest string) error {
	want := map[string]File{}
	for _, f := range img.Manifest.Files {
		want[f.Path] = f
	}

	tr, closer, err := openArchive(img.Path)
	if err != nil {
		return err
	}
	defer closer.Close()

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("reading image: %v", err)
		}
		if !strings.HasPrefix(hdr.Name, FilesPrefix) {
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("image contains unsupported entry type for %q", hdr.Name)
		}
		rel := strings.TrimPrefix(hdr.Name, FilesPrefix)
		entry, ok := want[rel]
		if !ok {
			return fmt.Errorf("image contains file %q that is not listed in the manifest", rel)
		}
		delete(want, rel)
		if err := extractFile(tr, entry, filepath.Join(dest, filepath.FromSlash(rel))); err != nil {
			return err
		}
	}
	if len(want) > 0 {
		for p := range want {
			return fmt.Errorf("file %q is listed in the manifest but missing from the archive", p)
		}
	}
	return nil
}

func extractFile(r io.Reader, entry File, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(entry.Mode)
	if runtime.GOOS == "windows" {
		mode = 0o644
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("extracting %s: %w", entry.Path, err)
	}
	if n != entry.Size {
		return fmt.Errorf("integrity check failed for %s: size %d does not match manifest (%d)", entry.Path, n, entry.Size)
	}
	if sum := hex.EncodeToString(h.Sum(nil)); sum != entry.SHA256 {
		return fmt.Errorf("integrity check failed for %s: sha256 mismatch — the image file is corrupt or was modified", entry.Path)
	}
	return nil
}

// openArchive opens path as a tar stream, transparently decompressing gzip.
func openArchive(path string) (*tar.Reader, io.Closer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot open image: %w", err)
	}
	br := bufio.NewReader(f)
	magic, err := br.Peek(2)
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("%s is not a dothing image: file too short", path)
	}
	var r io.Reader = br
	if magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			f.Close()
			return nil, nil, fmt.Errorf("%s: %v", path, err)
		}
		r = gz
	}
	return tar.NewReader(r), f, nil
}
