package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/SelfMadeRobot/dothing/internal/image"
)

func TestSubstitute(t *testing.T) {
	vars := map[string]string{"A": "1", "LONG_name2": "two"}
	cases := []struct{ in, want string }{
		{"${A}", "1"},
		{"x${A}y${LONG_name2}", "x1ytwo"},
		{"${UNKNOWN} stays", "${UNKNOWN} stays"},
		{"no refs", "no refs"},
		{"$A not braced", "$A not braced"},
		{"${A}${A}", "11"},
	}
	for _, tc := range cases {
		if got := Substitute(tc.in, vars); got != tc.want {
			t.Errorf("Substitute(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func targetVar() image.Variable {
	return image.Variable{Name: "TARGET", Prompt: "Where?", Default: "${HOME}/app", HasDefault: true, Target: true}
}

func TestResolveVarsWithSetsAndDefaults(t *testing.T) {
	m := &image.Manifest{Variables: []image.Variable{
		targetVar(),
		{Name: "NAME", Prompt: "name?"},
		{Name: "PORT", Prompt: "port?", Default: "8080", HasDefault: true},
	}}
	vars, err := resolveVars(m, Options{
		Target: filepath.Join(os.TempDir(), "x"),
		Sets:   map[string]string{"NAME": "acme"},
		Yes:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if vars["NAME"] != "acme" || vars["PORT"] != "8080" {
		t.Fatalf("vars = %v", vars)
	}
	if vars["OS"] != runtime.GOOS || vars["HOME"] == "" {
		t.Fatalf("builtins missing: %v", vars)
	}
	if !filepath.IsAbs(vars["TARGET"]) {
		t.Fatalf("TARGET not absolute: %q", vars["TARGET"])
	}
}

func TestResolveVarsTargetDefaultSubstitutesHome(t *testing.T) {
	m := &image.Manifest{Variables: []image.Variable{targetVar()}}
	vars, err := resolveVars(m, Options{Yes: true})
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if vars["TARGET"] != filepath.Join(home, "app") {
		t.Fatalf("TARGET = %q", vars["TARGET"])
	}
}

func TestResolveVarsErrors(t *testing.T) {
	base := []image.Variable{targetVar()}

	t.Run("yes without default", func(t *testing.T) {
		m := &image.Manifest{Variables: append(base, image.Variable{Name: "NAME", Prompt: "?"})}
		_, err := resolveVars(m, Options{Yes: true})
		if err == nil || !strings.Contains(err.Error(), "no default") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("unknown set", func(t *testing.T) {
		m := &image.Manifest{Variables: base}
		_, err := resolveVars(m, Options{Yes: true, Sets: map[string]string{"TYPO": "x"}})
		if err == nil || !strings.Contains(err.Error(), "TYPO") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("invalid choice", func(t *testing.T) {
		m := &image.Manifest{Variables: append(base,
			image.Variable{Name: "MODE", Prompt: "?", Choices: []string{"dev", "prod"}, Default: "dev", HasDefault: true})}
		_, err := resolveVars(m, Options{Yes: true, Sets: map[string]string{"MODE": "weird"}})
		if err == nil || !strings.Contains(err.Error(), "must be one of") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("non-interactive without answers", func(t *testing.T) {
		m := &image.Manifest{Variables: append(base, image.Variable{Name: "NAME", Prompt: "?"})}
		_, err := resolveVars(m, Options{Target: "/tmp/x"})
		if err == nil || !strings.Contains(err.Error(), "no terminal") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestResolveVarsSkipsInactiveQuestions(t *testing.T) {
	guarded := func(name string, conds ...[]string) image.Variable {
		return image.Variable{Name: name, Prompt: "?", Conditions: conds}
	}
	m := &image.Manifest{Variables: []image.Variable{
		targetVar(),
		{Name: "GEN", Prompt: "Generate?", Confirm: true, Default: "yes", HasDefault: true},
		// No default: asking it under --yes would fail.
		guarded("PASS", []string{"${GEN}"}),
	}}

	t.Run("condition false skips the question", func(t *testing.T) {
		vars, err := resolveVars(m, Options{Yes: true, Sets: map[string]string{"GEN": "no"}})
		if err != nil {
			t.Fatalf("a skipped question should not be required: %v", err)
		}
		if vars["PASS"] != "" {
			t.Errorf("PASS = %q, want empty", vars["PASS"])
		}
		if vars["GEN"] != "no" {
			t.Errorf("GEN = %q", vars["GEN"])
		}
	})

	t.Run("condition true requires the question", func(t *testing.T) {
		_, err := resolveVars(m, Options{Yes: true, Sets: map[string]string{"GEN": "yes"}})
		if err == nil || !strings.Contains(err.Error(), "PASS") {
			t.Fatalf("expected PASS to be required, got: %v", err)
		}
	})

	t.Run("pre-answering a skipped question is not an error", func(t *testing.T) {
		vars, err := resolveVars(m, Options{Yes: true,
			Sets: map[string]string{"GEN": "no", "PASS": "unused"}})
		if err != nil {
			t.Fatalf("--set for a skipped question should be accepted: %v", err)
		}
		if vars["PASS"] != "unused" {
			t.Errorf("PASS = %q", vars["PASS"])
		}
	})
}

func TestResolveVarsNestedConditions(t *testing.T) {
	m := &image.Manifest{Variables: []image.Variable{
		targetVar(),
		{Name: "OUTER", Prompt: "?", Default: "yes", HasDefault: true},
		{Name: "INNER", Prompt: "?", Default: "yes", HasDefault: true,
			Conditions: [][]string{{"${OUTER}"}}},
		{Name: "DEEP", Prompt: "?", Default: "deep", HasDefault: true,
			Conditions: [][]string{{"${OUTER}"}, {"${INNER}"}}},
	}}

	cases := []struct {
		outer, inner string
		wantDeep     string
	}{
		{"yes", "yes", "deep"},
		{"yes", "no", "deep"}, // skipped, falls back to its default
		{"no", "yes", "deep"},
	}
	for _, tc := range cases {
		vars, err := resolveVars(m, Options{Yes: true,
			Sets: map[string]string{"OUTER": tc.outer, "INNER": tc.inner}})
		if err != nil {
			t.Fatalf("OUTER=%s INNER=%s: %v", tc.outer, tc.inner, err)
		}
		if vars["DEEP"] != tc.wantDeep {
			t.Errorf("OUTER=%s INNER=%s → DEEP=%q, want %q", tc.outer, tc.inner, vars["DEEP"], tc.wantDeep)
		}
	}
}

func TestDestPath(t *testing.T) {
	target := filepath.FromSlash("/inst/root")
	if got := destPath(target, "sub/file"); got != filepath.FromSlash("/inst/root/sub/file") {
		t.Errorf("relative dest = %q", got)
	}
	abs := filepath.FromSlash("/etc/app.conf")
	if got := destPath(target, "/etc/app.conf"); runtime.GOOS != "windows" && got != abs {
		t.Errorf("absolute dest = %q", got)
	}
}
