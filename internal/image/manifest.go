// Package image packs a build context into a portable tar image and reads
// such images back (manifest + sha256-verified file tree).
package image

import (
	"fmt"
	"strings"
	"time"
)

// FormatVersion is the newest manifest format this binary understands.
// Version 2 added STAGE/ENDSTAGE/SAVE steps; version 3 added IF/ENDIF steps
// and CONFIRM variables; version 4 added questions that are only asked when
// their enclosing IF condition holds. An image is only stamped with the lowest
// version its contents require, so simple images stay readable by older
// binaries.
const FormatVersion = 4

// BaseFormatVersion is the format used by images that need no newer feature.
const BaseFormatVersion = 1

// ManifestName is the archive entry holding the manifest.
const ManifestName = "manifest.json"

// FilesPrefix is the archive directory holding the packed file tree.
const FilesPrefix = "files/"

// Manifest describes an image: metadata, the variables the installer must
// resolve, the ordered install steps, and per-file integrity data.
type Manifest struct {
	FormatVersion int        `json:"formatVersion"`
	Name          string     `json:"name"`
	Version       string     `json:"version"`
	Description   string     `json:"description,omitempty"`
	BuiltAt       time.Time  `json:"builtAt"`
	Variables     []Variable `json:"variables"`
	Steps         []Step     `json:"steps"`
	Files         []File     `json:"files"`
}

// Variable is an install-time input declared by ASK or TARGET.
type Variable struct {
	Name       string   `json:"name"`
	Prompt     string   `json:"prompt"`
	Default    string   `json:"default,omitempty"`
	HasDefault bool     `json:"hasDefault,omitempty"`
	Choices    []string `json:"choices,omitempty"`
	Target     bool     `json:"target,omitempty"`
	Confirm    bool     `json:"confirm,omitempty"`
	// Conditions are the enclosing IF conditions, outermost first. The
	// question is only asked when all of them hold.
	Conditions [][]string `json:"conditions,omitempty"`
}

// Step is one install-phase action. Args carry the raw (unsubstituted)
// directive arguments; see dofile.InstallStep for the per-type layout.
type Step struct {
	Type     string   `json:"type"`
	Platform string   `json:"platform,omitempty"`
	Args     []string `json:"args"`
}

// File records one packed file: its /-separated path inside the image tree,
// Unix permission bits, size and content hash.
type File struct {
	Path   string `json:"path"`
	Mode   uint32 `json:"mode"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Describe renders a step for step lists and error messages.
func (s Step) Describe() string {
	name := strings.ToUpper(s.Type)
	if s.Platform != "" {
		name += "@" + s.Platform
	}
	if len(s.Args) == 0 {
		return name
	}
	return name + " " + strings.Join(s.Args, " ")
}

// validatePath rejects image paths that could escape the extraction root.
func validatePath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return fmt.Errorf("invalid path %q in image", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." || seg == "" {
			return fmt.Errorf("invalid path %q in image", p)
		}
	}
	return nil
}
