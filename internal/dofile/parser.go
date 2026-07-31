package dofile

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
)

// ParseError is a Dofile syntax or validation error tied to a line.
type ParseError struct {
	File string
	Line int
	Msg  string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg)
}

var (
	varRefRe  = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	varNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// ParseFile parses and validates the Dofile at path.
func ParseFile(path string) (*Dofile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read Dofile: %w", err)
	}
	defer f.Close()
	return Parse(f, path)
}

// Parse parses and validates a Dofile read from r. name is used in error messages.
func Parse(r io.Reader, name string) (*Dofile, error) {
	p := &parser{file: name, df: &Dofile{}}
	if err := p.run(r); err != nil {
		return nil, err
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	return p.df, nil
}

type parser struct {
	file string
	df   *Dofile
	// stageLine is the line of the currently open STAGE block, or 0.
	stageLine int
}

func (p *parser) errf(line int, format string, args ...any) error {
	return &ParseError{File: p.file, Line: line, Msg: fmt.Sprintf(format, args...)}
}

func (p *parser) run(r io.Reader) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	physLine := 0
	for scanner.Scan() {
		physLine++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		startLine := physLine
		// Join continuation lines; comment lines inside a continuation are skipped.
		for strings.HasSuffix(line, "\\") {
			line = strings.TrimSuffix(line, "\\")
			next := ""
			for scanner.Scan() {
				physLine++
				next = strings.TrimSpace(scanner.Text())
				if !strings.HasPrefix(next, "#") {
					break
				}
				next = ""
			}
			line = strings.TrimSpace(line) + " " + next
			line = strings.TrimSpace(line)
		}
		if err := p.directive(startLine, line); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading Dofile: %w", err)
	}
	if p.stageLine != 0 {
		return p.errf(p.stageLine, "STAGE block is never closed; add an ENDSTAGE line")
	}
	return nil
}

func (p *parser) directive(line int, raw string) error {
	word, rest, _ := strings.Cut(raw, " ")
	rest = strings.TrimSpace(rest)
	name := strings.ToUpper(word)

	// Platform suffix: COPY@linux, RUN@windows, ...
	platform := ""
	if base, suffix, ok := strings.Cut(name, "@"); ok {
		plat := strings.ToLower(suffix)
		if !slices.Contains(ValidPlatforms, plat) {
			return p.errf(line, "unknown platform %q in %q (valid: %s)", suffix, word, strings.Join(ValidPlatforms, ", "))
		}
		if base != "COPY" && base != "RUN" && base != "SAVE" {
			return p.errf(line, "platform suffix @%s is only allowed on COPY, RUN and SAVE, not %s", plat, base)
		}
		name, platform = base, plat
	}

	switch name {
	case "NAME", "VERSION", "DESCRIPTION", "ADD", "ASK", "TARGET", "COPY", "MKDIR", "TEMPLATE", "MESSAGE",
		"STAGE", "ENDSTAGE", "SAVE":
		args, err := tokenize(rest)
		if err != nil {
			return p.errf(line, "%s: %v", name, err)
		}
		return p.typed(line, name, platform, args)
	case "RUN":
		if rest == "" {
			return p.errf(line, "RUN requires a command")
		}
		p.df.Steps = append(p.df.Steps, InstallStep{Type: StepRun, Platform: platform, Args: []string{rest}, Line: line})
		return nil
	default:
		return p.errf(line, "unknown directive %q", word)
	}
}

func (p *parser) typed(line int, name, platform string, args []string) error {
	need := func(min, max int, usage string) error {
		if len(args) < min || (max >= 0 && len(args) > max) {
			return p.errf(line, "%s requires %s", name, usage)
		}
		return nil
	}

	switch name {
	case "NAME":
		if err := need(1, 1, "exactly one argument: NAME <name>"); err != nil {
			return err
		}
		p.df.Name = args[0]
	case "VERSION":
		if err := need(1, 1, "exactly one argument: VERSION <version>"); err != nil {
			return err
		}
		p.df.Version = args[0]
	case "DESCRIPTION":
		if err := need(1, -1, `an argument: DESCRIPTION "text"`); err != nil {
			return err
		}
		p.df.Description = strings.Join(args, " ")
	case "ADD":
		if err := need(2, -1, "at least two arguments: ADD <src>... <dst>"); err != nil {
			return err
		}
		p.df.Adds = append(p.df.Adds, AddStep{Sources: args[:len(args)-1], Dest: args[len(args)-1], Line: line})
	case "ASK":
		return p.ask(line, args)
	case "TARGET":
		return p.target(line, args)
	case "COPY":
		if err := need(2, -1, "at least two arguments: COPY <image-src>... <dst>"); err != nil {
			return err
		}
		p.df.Steps = append(p.df.Steps, InstallStep{Type: StepCopy, Platform: platform, Args: args, Line: line})
	case "MKDIR":
		if err := need(1, 1, "exactly one argument: MKDIR <path>"); err != nil {
			return err
		}
		p.df.Steps = append(p.df.Steps, InstallStep{Type: StepMkdir, Args: args, Line: line})
	case "TEMPLATE":
		if err := need(2, 2, "exactly two arguments: TEMPLATE <image-src> <dst>"); err != nil {
			return err
		}
		p.df.Steps = append(p.df.Steps, InstallStep{Type: StepTemplate, Args: args, Line: line})
	case "MESSAGE":
		if err := need(1, -1, `an argument: MESSAGE "text"`); err != nil {
			return err
		}
		p.df.Steps = append(p.df.Steps, InstallStep{Type: StepMessage, Args: []string{strings.Join(args, " ")}, Line: line})
	case "STAGE":
		if err := need(0, 1, "at most one argument: STAGE [name]"); err != nil {
			return err
		}
		if p.stageLine != 0 {
			return p.errf(line, "STAGE blocks cannot be nested; the block opened at line %d is still open", p.stageLine)
		}
		p.stageLine = line
		p.df.Steps = append(p.df.Steps, InstallStep{Type: StepStage, Args: args, Line: line})
	case "ENDSTAGE":
		if err := need(0, 0, "no arguments"); err != nil {
			return err
		}
		if p.stageLine == 0 {
			return p.errf(line, "ENDSTAGE without a matching STAGE")
		}
		p.stageLine = 0
		p.df.Steps = append(p.df.Steps, InstallStep{Type: StepEndStage, Line: line})
	case "SAVE":
		if err := need(2, -1, "at least two arguments: SAVE <stage-src>... <dst>"); err != nil {
			return err
		}
		if p.stageLine == 0 {
			return p.errf(line, "SAVE is only allowed inside a STAGE block (it copies results out of the stage)")
		}
		p.df.Steps = append(p.df.Steps, InstallStep{Type: StepSave, Platform: platform, Args: args, Line: line})
	}
	return nil
}

func (p *parser) ask(line int, args []string) error {
	if len(args) < 2 {
		return p.errf(line, `ASK requires at least a variable name and a prompt: ASK VARNAME "Question" [default]`)
	}
	v := Variable{Name: args[0], Prompt: args[1], Line: line}
	if !varNameRe.MatchString(v.Name) {
		return p.errf(line, "invalid variable name %q", v.Name)
	}
	if slices.Contains(Builtins, v.Name) {
		if v.Name == "TARGET" {
			return p.errf(line, "use the TARGET directive instead of ASK TARGET")
		}
		return p.errf(line, "%s is a built-in variable and cannot be redeclared", v.Name)
	}
	rest := args[2:]
	if len(rest) > 0 && strings.EqualFold(rest[0], "CHOICE") {
		if len(rest) != 2 {
			return p.errf(line, `ASK ... CHOICE requires a choice list: ASK VARNAME "Question" CHOICE a|b|c`)
		}
		v.Choices = strings.Split(rest[1], "|")
		for _, c := range v.Choices {
			if strings.TrimSpace(c) == "" {
				return p.errf(line, "empty choice in %q", rest[1])
			}
		}
		v.Default, v.HasDefault = v.Choices[0], true
	} else if len(rest) > 0 {
		v.Default, v.HasDefault = strings.Join(rest, " "), true
	}
	p.df.Variables = append(p.df.Variables, v)
	return nil
}

func (p *parser) target(line int, args []string) error {
	if len(args) < 1 {
		return p.errf(line, `TARGET requires a prompt: TARGET "Question" [default]`)
	}
	if p.df.TargetVariable() != nil {
		return p.errf(line, "duplicate TARGET directive")
	}
	v := Variable{Name: "TARGET", Prompt: args[0], IsTarget: true, Line: line}
	if len(args) > 1 {
		v.Default, v.HasDefault = strings.Join(args[1:], " "), true
	}
	p.df.Variables = append(p.df.Variables, v)
	return nil
}

// validate checks for duplicate variables and undeclared ${VAR} references.
func (p *parser) validate() error {
	declared := map[string]int{}
	for _, b := range Builtins {
		declared[b] = 0
	}
	for _, v := range p.df.Variables {
		if v.IsTarget {
			continue // TARGET is already a builtin name
		}
		if prev, ok := declared[v.Name]; ok && prev != 0 {
			return p.errf(v.Line, "variable %s already declared at line %d", v.Name, prev)
		}
		declared[v.Name] = v.Line
	}

	// inStage relaxes the check for ${STAGE}, which only exists while a
	// STAGE block is open.
	check := func(line int, s string, inStage bool) error {
		for _, m := range varRefRe.FindAllStringSubmatch(s, -1) {
			if _, ok := declared[m[1]]; !ok {
				return p.errf(line, "reference to undeclared variable ${%s} (declare it with ASK, or use one of the built-ins: %s)", m[1], strings.Join(Builtins, ", "))
			}
			if m[1] == "STAGE" && !inStage {
				return p.errf(line, "${STAGE} is only available inside a STAGE block")
			}
		}
		return nil
	}
	for _, v := range p.df.Variables {
		if err := check(v.Line, v.Default, false); err != nil {
			return err
		}
	}
	inStage := false
	for _, s := range p.df.Steps {
		switch s.Type {
		case StepStage:
			inStage = true
		case StepEndStage:
			inStage = false
		}
		for _, a := range s.Args {
			if err := check(s.Line, a, inStage); err != nil {
				return err
			}
		}
	}
	return nil
}

// tokenize splits a directive argument string on whitespace, honoring
// double-quoted tokens with \" and \\ escapes.
func tokenize(s string) ([]string, error) {
	var (
		tokens []string
		cur    strings.Builder
		inTok  bool
		quoted bool
	)
	flush := func() {
		if inTok {
			tokens = append(tokens, cur.String())
			cur.Reset()
			inTok = false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted:
			switch c {
			case '\\':
				if i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
					i++
					cur.WriteByte(s[i])
				} else {
					cur.WriteByte(c)
				}
			case '"':
				quoted = false
			default:
				cur.WriteByte(c)
			}
		case c == '"':
			quoted = true
			inTok = true
		case c == ' ' || c == '\t':
			flush()
		default:
			inTok = true
			cur.WriteByte(c)
		}
	}
	if quoted {
		return nil, fmt.Errorf("unterminated quoted string")
	}
	flush()
	return tokens, nil
}
