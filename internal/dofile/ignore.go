package dofile

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Ignore holds .doignore patterns (a pragmatic gitignore subset: blank lines,
// # comments, ! negation, / anchoring, trailing / for directories, * ? and **
// globs). The last matching pattern wins.
type Ignore struct {
	patterns []ignorePattern
}

type ignorePattern struct {
	segs    []string
	negate  bool
	dirOnly bool
	rooted  bool // pattern contains a slash: match from the context root
}

// LoadIgnore reads <dir>/.doignore. A missing file yields an empty matcher.
func LoadIgnore(dir string) (*Ignore, error) {
	ig := &Ignore{}
	f, err := os.Open(filepath.Join(dir, ".doignore"))
	if err != nil {
		if os.IsNotExist(err) {
			return ig, nil
		}
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := ignorePattern{}
		if strings.HasPrefix(line, "!") {
			p.negate = true
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			p.dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		p.rooted = strings.Contains(line, "/") // a slash anywhere anchors the pattern
		line = strings.TrimPrefix(line, "/")
		p.segs = strings.Split(line, "/")
		if len(p.segs) > 0 && p.segs[0] != "" {
			ig.patterns = append(ig.patterns, p)
		}
	}
	return ig, scanner.Err()
}

// Ignored reports whether the slash-separated path rel (relative to the
// context root) should be excluded from the image.
func (ig *Ignore) Ignored(rel string, isDir bool) bool {
	rel = strings.Trim(path.Clean(rel), "/")
	if rel == "." || rel == "" {
		return false
	}
	ignored := false
	for _, p := range ig.patterns {
		if p.dirOnly && !isDir {
			continue
		}
		if p.matches(rel) {
			ignored = !p.negate
		}
	}
	return ignored
}

func (p ignorePattern) matches(rel string) bool {
	segs := strings.Split(rel, "/")
	if p.rooted {
		return matchSegs(p.segs, segs)
	}
	// Unrooted: match against the basename (like gitignore's "*.log").
	return matchSegs(p.segs, segs[len(segs)-1:])
}

// matchSegs matches pattern segments against path segments; "**" spans any
// number of segments.
func matchSegs(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(segs); i++ {
			if matchSegs(pat[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	ok, err := path.Match(pat[0], segs[0])
	if err != nil || !ok {
		return false
	}
	return matchSegs(pat[1:], segs[1:])
}
