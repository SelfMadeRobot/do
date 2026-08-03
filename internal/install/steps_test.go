package install

import (
	"strings"
	"testing"

	"github.com/SelfMadeRobot/dothing/internal/image"
)

// selected runs selectSteps and renders the result as "TYPE arg, TYPE arg",
// with stage nesting shown as a leading ">".
func selected(t *testing.T, steps []image.Step, vars map[string]string) string {
	t.Helper()
	got, err := selectSteps(&image.Manifest{Steps: steps}, vars)
	if err != nil {
		t.Fatalf("selectSteps: %v", err)
	}
	var parts []string
	for _, s := range got {
		parts = append(parts, strings.TrimSpace(strings.Repeat(">", s.depth)+strings.ToUpper(s.Type)+" "+strings.Join(s.Args, " ")))
	}
	return strings.Join(parts, ", ")
}

func step(typ string, args ...string) image.Step {
	return image.Step{Type: typ, Args: args}
}

func TestSelectStepsDropsFalseBranches(t *testing.T) {
	steps := []image.Step{
		step("mkdir", "always"),
		step("if", "${WANT}"),
		step("mkdir", "optional"),
		step("endif"),
		step("message", "done"),
	}

	if got, want := selected(t, steps, map[string]string{"WANT": "yes"}),
		"MKDIR always, MKDIR optional, MESSAGE done"; got != want {
		t.Errorf("WANT=yes → %q, want %q", got, want)
	}
	if got, want := selected(t, steps, map[string]string{"WANT": "no"}),
		"MKDIR always, MESSAGE done"; got != want {
		t.Errorf("WANT=no → %q, want %q", got, want)
	}
}

func TestSelectStepsSkipsWholeStage(t *testing.T) {
	steps := []image.Step{
		step("if", "${WANT}"),
		step("stage", "build"),
		step("run", "./gen"),
		step("save", "out/", "www/"),
		step("endstage"),
		step("endif"),
		step("message", "done"),
	}

	if got, want := selected(t, steps, map[string]string{"WANT": "yes"}),
		"STAGE build, >RUN ./gen, >SAVE out/ www/, ENDSTAGE, MESSAGE done"; got != want {
		t.Errorf("WANT=yes → %q, want %q", got, want)
	}
	if got, want := selected(t, steps, map[string]string{"WANT": "no"}), "MESSAGE done"; got != want {
		t.Errorf("WANT=no → %q, want %q", got, want)
	}
}

func TestSelectStepsNestedConditions(t *testing.T) {
	steps := []image.Step{
		step("if", "${OUTER}"),
		step("mkdir", "outer"),
		step("if", "${INNER}"),
		step("mkdir", "inner"),
		step("endif"),
		step("mkdir", "after-inner"),
		step("endif"),
	}

	cases := []struct {
		outer, inner string
		want         string
	}{
		{"yes", "yes", "MKDIR outer, MKDIR inner, MKDIR after-inner"},
		{"yes", "no", "MKDIR outer, MKDIR after-inner"},
		{"no", "yes", ""},
		{"no", "no", ""},
	}
	for _, tc := range cases {
		vars := map[string]string{"OUTER": tc.outer, "INNER": tc.inner}
		if got := selected(t, steps, vars); got != tc.want {
			t.Errorf("OUTER=%s INNER=%s → %q, want %q", tc.outer, tc.inner, got, tc.want)
		}
	}
}

func TestSelectStepsComparisonCondition(t *testing.T) {
	steps := []image.Step{
		step("if", "${MODE}", "==", "prod"),
		step("run", "./build --release"),
		step("endif"),
	}
	if got := selected(t, steps, map[string]string{"MODE": "prod"}); got != "RUN ./build --release" {
		t.Errorf("MODE=prod → %q", got)
	}
	if got := selected(t, steps, map[string]string{"MODE": "dev"}); got != "" {
		t.Errorf("MODE=dev → %q, want no steps", got)
	}
}

// A condition inside a skipped branch must not be evaluated as if it were
// live, and a malformed one there must not abort the install.
func TestSelectStepsIgnoresConditionsInSkippedBranches(t *testing.T) {
	steps := []image.Step{
		step("if", "no"),
		step("if", "totally", "bogus", "condition", "here"),
		step("mkdir", "never"),
		step("endif"),
		step("endif"),
		step("message", "done"),
	}
	if got := selected(t, steps, nil); got != "MESSAGE done" {
		t.Errorf("got %q, want %q", got, "MESSAGE done")
	}
}

func TestSelectStepsRejectsMalformedLiveCondition(t *testing.T) {
	steps := []image.Step{step("if", "a", "=?", "b"), step("endif")}
	if _, err := selectSteps(&image.Manifest{Steps: steps}, nil); err == nil {
		t.Fatal("expected an error for a malformed condition")
	}
}
