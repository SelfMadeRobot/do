package install

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/SelfMadeRobot/dothing/internal/cond"
	"github.com/SelfMadeRobot/dothing/internal/image"
)

var (
	titleStyle   = lipgloss.NewStyle().Bold(true)
	dimStyle     = lipgloss.NewStyle().Faint(true)
	stepStyle    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "63", Dark: "111"})
	messageStyle = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "28", Dark: "78"})
	headerBox    = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.AdaptiveColor{Light: "63", Dark: "111"}).
			Padding(0, 2)
)

// stagePlaceholder stands in for ${STAGE} in the plan shown before install,
// where no stage directory exists yet.
const stagePlaceholder = "<stage>"

// resolvedStep is a manifest step selected for this platform, with its
// nesting depth so listings can indent the contents of STAGE blocks.
type resolvedStep struct {
	image.Step
	depth int
}

// Run performs (or, with --dry-run, previews) the installation of img.
func Run(img *image.Image, opts Options, out io.Writer) error {
	m := img.Manifest

	printHeader(out, m)

	vars, err := resolveVars(m, opts)
	if err != nil {
		return err
	}
	target := vars["TARGET"]
	if target == "" {
		return fmt.Errorf("this image declares no TARGET variable; it was built with an incompatible dothing version")
	}

	steps, err := selectSteps(m, vars)
	if err != nil {
		return err
	}
	printPlan(out, steps, vars, target)

	if opts.DryRun {
		fmt.Fprintf(out, "\n%s\n", dimStyle.Render("Dry run: nothing was installed."))
		return nil
	}

	if !opts.Yes {
		if !opts.Interactive {
			return fmt.Errorf("cannot ask for confirmation: no terminal available — use --yes")
		}
		ok, err := confirm("Proceed with the installation?")
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(out, "Installation cancelled. Nothing was changed.")
			return nil
		}
	}

	// Extract the whole verified file tree once; steps then read from it.
	tmp, err := os.MkdirTemp("", "dothing-install-*")
	if err != nil {
		return fmt.Errorf("cannot create a temporary directory: %v", err)
	}
	defer os.RemoveAll(tmp)
	fmt.Fprintf(out, "\n%s\n", dimStyle.Render("Verifying image integrity..."))
	if err := img.ExtractAll(tmp); err != nil {
		return err
	}

	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("cannot create install directory %s: %v", target, err)
	}

	r := &runner{m: m, imgDir: tmp, target: target, vars: vars, out: out}
	defer r.discardStage()

	for i, s := range steps {
		args := r.resolve(s.Args)
		fmt.Fprintf(out, "%s%s %s\n",
			indent(s.depth),
			stepStyle.Render(fmt.Sprintf("[%d/%d]", i+1, len(steps))),
			describe(s.Step, args))
		if err := r.exec(s.Step, args); err != nil {
			return r.stepFailure(i, len(steps), s.Step, args, err)
		}
	}

	fmt.Fprintf(out, "\n%s\n", titleStyle.Render(fmt.Sprintf("✓ %s %s installed to %s", m.Name, m.Version, target)))
	return nil
}

func printHeader(out io.Writer, m *image.Manifest) {
	header := titleStyle.Render(fmt.Sprintf("%s %s", m.Name, m.Version))
	if m.Description != "" {
		header += "\n" + m.Description
	}
	fmt.Fprintln(out, headerBox.Render(header))
}

// printPlan lists the steps that will run, before anything is touched.
func printPlan(out io.Writer, steps []resolvedStep, vars map[string]string, target string) {
	fmt.Fprintf(out, "\n%s\n", titleStyle.Render(fmt.Sprintf("Install to %s — %d step(s):", target, len(steps))))

	plan := make(map[string]string, len(vars)+1)
	for k, v := range vars {
		plan[k] = v
	}
	plan["STAGE"] = stagePlaceholder

	for i, s := range steps {
		args := make([]string, len(s.Args))
		for j, a := range s.Args {
			args[j] = Substitute(a, plan)
		}
		fmt.Fprintf(out, "  %2d. %s%s\n", i+1, indent(s.depth), describe(s.Step, args))
	}
}

// selectSteps produces the steps that will actually run: those meant for
// another platform are dropped, IF blocks whose condition is false are dropped
// whole, and the IF/ENDIF markers themselves are removed. Conditions can be
// settled here because every variable is resolved before the first step runs.
// Each surviving step records how deeply it nests in STAGE blocks, for
// indentation.
func selectSteps(m *image.Manifest, vars map[string]string) ([]resolvedStep, error) {
	var steps []resolvedStep
	depth := 0
	ifDepth := 0
	skipFrom := 0 // innermost IF depth whose body is being skipped, 0 = running

	for _, s := range m.Steps {
		switch s.Type {
		case stepIf:
			ifDepth++
			if skipFrom == 0 {
				args := make([]string, len(s.Args))
				for i, a := range s.Args {
					args[i] = Substitute(a, vars)
				}
				ok, err := cond.Eval(args)
				if err != nil {
					return nil, fmt.Errorf("IF %s: %v", strings.Join(s.Args, " "), err)
				}
				if !ok {
					skipFrom = ifDepth
				}
			}
			continue
		case stepEndIf:
			if skipFrom == ifDepth {
				skipFrom = 0
			}
			if ifDepth > 0 {
				ifDepth--
			}
			continue
		}

		if skipFrom != 0 {
			continue
		}
		if s.Platform != "" && s.Platform != runtime.GOOS {
			continue
		}

		switch s.Type {
		case stepEndStage:
			if depth > 0 {
				depth--
			}
			steps = append(steps, resolvedStep{Step: s, depth: depth})
		case stepStage:
			steps = append(steps, resolvedStep{Step: s, depth: depth})
			depth++
		default:
			steps = append(steps, resolvedStep{Step: s, depth: depth})
		}
	}
	return steps, nil
}

func indent(depth int) string {
	return strings.Repeat("  ", depth)
}

func describe(s image.Step, args []string) string {
	name := strings.ToUpper(s.Type)
	if s.Platform != "" {
		name += "@" + s.Platform
	}
	if len(args) == 0 {
		return name
	}
	return name + " " + strings.Join(args, " ")
}

// Step type names as they appear in the manifest.
const (
	stepCopy     = "copy"
	stepRun      = "run"
	stepMkdir    = "mkdir"
	stepTemplate = "template"
	stepMessage  = "message"
	stepStage    = "stage"
	stepEndStage = "endstage"
	stepSave     = "save"
	stepIf       = "if"
	stepEndIf    = "endif"
)

// runner executes install steps, tracking the open STAGE block (if any).
type runner struct {
	m      *image.Manifest
	imgDir string // extracted, verified image tree
	target string
	vars   map[string]string
	out    io.Writer

	stageDir  string // temporary stage directory, "" outside a STAGE block
	stageName string
	keepStage bool // a step failed: keep the stage for inspection
}

// base is the directory relative install paths resolve against: the open
// stage, or ${TARGET} outside a STAGE block.
func (r *runner) base() string {
	if r.stageDir != "" {
		return r.stageDir
	}
	return r.target
}

func (r *runner) resolve(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = Substitute(a, r.vars)
	}
	return out
}

func (r *runner) exec(s image.Step, args []string) error {
	switch s.Type {
	case stepCopy:
		return r.copy(args)
	case stepTemplate:
		return r.template(args)
	case stepMkdir:
		return os.MkdirAll(destPath(r.base(), args[0]), 0o755)
	case stepRun:
		return r.run(args[0])
	case stepMessage:
		fmt.Fprintln(r.out, messageStyle.Render(args[0]))
		return nil
	case stepStage:
		return r.openStage(args)
	case stepEndStage:
		return r.closeStage()
	case stepSave:
		return r.save(args)
	default:
		return fmt.Errorf("unknown step type %q — this image needs a newer version of dothing", s.Type)
	}
}

// openStage creates a scratch directory that install steps write into until
// the matching ENDSTAGE.
func (r *runner) openStage(args []string) error {
	dir, err := os.MkdirTemp("", "dothing-stage-*")
	if err != nil {
		return fmt.Errorf("cannot create a temporary stage directory: %v", err)
	}
	r.stageDir = dir
	r.stageName = ""
	if len(args) > 0 {
		r.stageName = args[0]
	}
	r.vars["STAGE"] = dir
	fmt.Fprintf(r.out, "%s\n", dimStyle.Render("      working in "+dir))
	return nil
}

// closeStage deletes the scratch directory; anything not SAVEd is discarded.
func (r *runner) closeStage() error {
	if r.stageDir == "" {
		return nil
	}
	dir := r.stageDir
	r.stageDir, r.stageName = "", ""
	delete(r.vars, "STAGE")
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("cannot remove the stage directory %s: %v", dir, err)
	}
	return nil
}

// discardStage cleans up a stage left open by an aborted install, unless a
// step failed — then it is kept so the user can inspect what went wrong.
func (r *runner) discardStage() {
	if r.stageDir != "" && !r.keepStage {
		os.RemoveAll(r.stageDir)
	}
}

// copy places files from the image tree into the stage (or ${TARGET}).
func (r *runner) copy(args []string) error {
	srcs, dst := args[:len(args)-1], args[len(args)-1]
	dstIsDir := strings.HasSuffix(dst, "/") || len(srcs) > 1
	base := destPath(r.base(), dst)

	for _, src := range srcs {
		files, isDir, err := imageMatches(r.m, src)
		if err != nil {
			return err
		}
		srcRoot := strings.Trim(path.Clean(strings.TrimPrefix(src, "/")), "/")
		for _, f := range files {
			var out string
			switch {
			case isDir:
				rel := strings.TrimPrefix(strings.TrimPrefix(f.Path, srcRoot), "/")
				out = filepath.Join(base, filepath.FromSlash(rel))
			case dstIsDir:
				out = filepath.Join(base, path.Base(f.Path))
			default:
				out = base
			}
			if err := copyFile(filepath.Join(r.imgDir, filepath.FromSlash(f.Path)), out, f.Mode); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *runner) template(args []string) error {
	src, dst := args[0], args[1]
	files, isDir, err := imageMatches(r.m, src)
	if err != nil {
		return err
	}
	if isDir {
		return fmt.Errorf("TEMPLATE source %q is a directory; it must be a single file", src)
	}
	f := files[0]
	content, err := os.ReadFile(filepath.Join(r.imgDir, filepath.FromSlash(f.Path)))
	if err != nil {
		return err
	}
	out := destPath(r.base(), dst)
	if strings.HasSuffix(dst, "/") {
		out = filepath.Join(out, path.Base(f.Path))
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, []byte(Substitute(string(content), r.vars)), fileMode(f.Mode))
}

func (r *runner) run(command string) error {
	cmd := shellCommand(command)
	cmd.Dir = r.base()
	cmd.Env = os.Environ()
	for k, v := range r.vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdout = r.out
	cmd.Stderr = r.out
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			return fmt.Errorf("command exited with an error (%v)", err)
		}
		return fmt.Errorf("could not run command: %v", err)
	}
	return nil
}

// save copies results out of the open stage into ${TARGET}. Sources are
// stage-relative and may contain glob patterns; a directory source copies its
// contents, like COPY.
func (r *runner) save(args []string) error {
	if r.stageDir == "" {
		return fmt.Errorf("SAVE outside a STAGE block")
	}
	srcs, dst := args[:len(args)-1], args[len(args)-1]
	dstIsDir := strings.HasSuffix(dst, "/") || len(srcs) > 1
	base := destPath(r.target, dst)

	var matches []string
	for _, src := range srcs {
		m, err := filepath.Glob(filepath.Join(r.stageDir, filepath.FromSlash(src)))
		if err != nil {
			return fmt.Errorf("bad pattern %q: %v", src, err)
		}
		if len(m) == 0 {
			return fmt.Errorf("nothing in the stage matches %q — did the previous steps produce it?", src)
		}
		matches = append(matches, m...)
	}
	if len(matches) > 1 {
		dstIsDir = true
	}

	for _, m := range matches {
		if !withinStage(r.stageDir, m) {
			return fmt.Errorf("SAVE source %q resolves outside the stage directory", m)
		}
		info, err := os.Lstat(m)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			return fmt.Errorf("%s is a symlink; SAVE copies regular files and directories only", m)
		case info.IsDir():
			if err := copyTree(m, base); err != nil {
				return err
			}
		default:
			out := base
			if dstIsDir {
				out = filepath.Join(base, filepath.Base(m))
			}
			if err := copyFile(m, out, uint32(info.Mode().Perm())); err != nil {
				return err
			}
		}
	}
	return nil
}

// stepFailure reports which step failed and what was left behind.
func (r *runner) stepFailure(i, total int, s image.Step, args []string, err error) error {
	msg := fmt.Sprintf("step %d of %d (%s) failed: %v\n\nFiles already installed in %s were left in place; you can remove them by hand or fix the problem and re-run the install.",
		i+1, total, describe(s, args), err, r.target)
	if r.stageDir != "" {
		r.keepStage = true
		msg += fmt.Sprintf("\nThe temporary stage directory was kept for inspection: %s", r.stageDir)
	}
	return fmt.Errorf("%s", msg)
}

// destPath resolves a destination: relative paths land under base.
func destPath(base, dst string) string {
	d := filepath.FromSlash(dst)
	if filepath.IsAbs(d) {
		return filepath.Clean(d)
	}
	return filepath.Join(base, d)
}

// withinStage reports whether p stays inside the stage directory.
func withinStage(stage, p string) bool {
	rel, err := filepath.Rel(stage, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// imageMatches expands one COPY/TEMPLATE source against the packed tree:
// an exact file path, or a directory prefix (all files below it).
func imageMatches(m *image.Manifest, src string) (files []image.File, isDir bool, err error) {
	clean := strings.Trim(path.Clean(strings.TrimPrefix(src, "/")), "/")
	if clean == "." || clean == "" {
		return m.Files, true, nil
	}
	prefix := clean + "/"
	for _, f := range m.Files {
		if f.Path == clean {
			return []image.File{f}, false, nil
		}
		if strings.HasPrefix(f.Path, prefix) {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return nil, false, fmt.Errorf("the image contains no file or directory named %q", src)
	}
	return files, true, nil
}

// copyTree copies the contents of src into dst, preserving modes on Unix.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink; SAVE copies regular files and directories only", p)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyFile(p, out, uint32(info.Mode().Perm()))
	})
}

func copyFile(src, dst string, mode uint32) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileMode(mode))
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// fileMode maps a manifest mode to an on-disk permission, ignoring modes on
// Windows where Unix permission bits do not apply.
func fileMode(mode uint32) os.FileMode {
	if runtime.GOOS == "windows" {
		return 0o644
	}
	return os.FileMode(mode)
}
