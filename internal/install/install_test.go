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
