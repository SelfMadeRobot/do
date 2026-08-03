package install

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/charmbracelet/huh"

	"github.com/SelfMadeRobot/dothing/internal/cond"
	"github.com/SelfMadeRobot/dothing/internal/image"
)

// Options controls how an install run resolves variables and executes.
type Options struct {
	Target      string            // pre-answered TARGET (--target)
	Sets        map[string]string // pre-answered variables (--set)
	Yes         bool              // accept defaults, skip confirmation (--yes)
	DryRun      bool              // resolve and print steps, touch nothing (--dry-run)
	Interactive bool              // stdin is a terminal: prompting is allowed
}

// resolveVars produces the full variable map: built-ins (OS, HOME), then each
// declared variable in Dofile order from --target/--set, prompts, or defaults.
func resolveVars(m *image.Manifest, opts Options) (map[string]string, error) {
	vars := map[string]string{"OS": runtime.GOOS}
	if home, err := os.UserHomeDir(); err == nil {
		vars["HOME"] = home
	}

	unused := map[string]bool{}
	for k := range opts.Sets {
		unused[k] = true
	}

	for _, v := range m.Variables {
		// Questions inside an IF block are only asked when it applies. The
		// conditions can be settled here because they may only depend on
		// answers already collected, which the build step enforces.
		active, err := variableActive(v, vars)
		if err != nil {
			return nil, err
		}
		if !active {
			vars[v.Name] = skippedValue(v, opts, unused, vars)
			continue
		}

		val, err := resolveOne(v, vars, opts, unused)
		if err != nil {
			return nil, err
		}
		if v.Target {
			if val == "" {
				return nil, fmt.Errorf("the install directory cannot be empty")
			}
			abs, err := filepath.Abs(filepath.FromSlash(val))
			if err != nil {
				return nil, fmt.Errorf("invalid install directory %q: %v", val, err)
			}
			val = abs
		}
		vars[v.Name] = val
	}

	if len(unused) > 0 {
		names := make([]string, 0, len(unused))
		for k := range unused {
			names = append(names, k)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("--set given for variable(s) this image does not ask for: %s", strings.Join(names, ", "))
	}
	return vars, nil
}

// variableActive reports whether a question's enclosing IF conditions hold.
func variableActive(v image.Variable, vars map[string]string) (bool, error) {
	for _, c := range v.Conditions {
		args := make([]string, len(c))
		for i, a := range c {
			args[i] = Substitute(a, vars)
		}
		ok, err := cond.Eval(args)
		if err != nil {
			return false, fmt.Errorf("the condition around %s is invalid: %v", v.Name, err)
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// skippedValue is what an unasked question resolves to: an explicit --set if
// one was given, otherwise its default. Steps that use it are skipped by the
// same condition, but this keeps ${VAR} from surviving into any other text.
func skippedValue(v image.Variable, opts Options, unused map[string]bool, vars map[string]string) string {
	val := v.Default
	if set, ok := opts.Sets[v.Name]; ok {
		delete(unused, v.Name) // pre-answering a skipped question is not an error
		val = set
	}
	val = Substitute(val, vars)
	if v.Confirm {
		return cond.Normalize(val)
	}
	return val
}

func resolveOne(v image.Variable, vars map[string]string, opts Options, unused map[string]bool) (string, error) {
	def := Substitute(v.Default, vars)

	if v.Target && opts.Target != "" {
		return opts.Target, nil
	}
	if val, ok := opts.Sets[v.Name]; ok {
		delete(unused, v.Name)
		if v.Confirm {
			return cond.Normalize(val), nil
		}
		if err := checkChoice(v, val); err != nil {
			return "", err
		}
		return val, nil
	}
	if opts.Yes {
		if !v.HasDefault {
			return "", fmt.Errorf("--yes given, but %s has no default value; provide it with --set %s=<value>", v.Name, v.Name)
		}
		return def, nil
	}
	if !opts.Interactive {
		return "", fmt.Errorf("cannot ask for %s: no terminal available — use --set %s=<value>, or --yes to accept defaults", v.Name, v.Name)
	}
	return prompt(v, def)
}

func checkChoice(v image.Variable, val string) error {
	if len(v.Choices) == 0 || slices.Contains(v.Choices, val) {
		return nil
	}
	return fmt.Errorf("invalid value %q for %s: must be one of %s", val, v.Name, strings.Join(v.Choices, ", "))
}

// prompt asks one question with huh; Enter accepts the (pre-filled) default.
func prompt(v image.Variable, def string) (string, error) {
	var val string
	var field huh.Field
	switch {
	case v.Confirm:
		answer := cond.Truthy(def)
		field = huh.NewConfirm().Title(v.Prompt).Value(&answer)
		if err := huh.NewForm(huh.NewGroup(field)).Run(); err != nil {
			return "", fmt.Errorf("installation cancelled")
		}
		return cond.Normalize(fmt.Sprint(answer)), nil
	case len(v.Choices) > 0:
		val = def
		field = huh.NewSelect[string]().
			Title(v.Prompt).
			Options(huh.NewOptions(v.Choices...)...).
			Value(&val)
	default:
		val = def
		input := huh.NewInput().Title(v.Prompt).Value(&val)
		if def != "" {
			input = input.Description("Press Enter to accept the suggested value.")
		}
		field = input
	}
	if err := huh.NewForm(huh.NewGroup(field)).Run(); err != nil {
		return "", fmt.Errorf("installation cancelled")
	}
	val = strings.TrimSpace(val)
	if err := checkChoice(v, val); err != nil {
		return "", err
	}
	return val, nil
}

// confirm shows a yes/no question; used before touching the filesystem.
func confirm(title string) (bool, error) {
	ok := true
	err := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title(title).Affirmative("Install").Negative("Cancel").Value(&ok),
	)).Run()
	if err != nil {
		return false, fmt.Errorf("installation cancelled")
	}
	return ok, nil
}
