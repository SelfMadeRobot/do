package dofile

import (
	"strings"
	"testing"
)

func parse(t *testing.T, src string) (*Dofile, error) {
	t.Helper()
	return Parse(strings.NewReader(src), "Dofile")
}

func mustParse(t *testing.T, src string) *Dofile {
	t.Helper()
	df, err := parse(t, src)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	return df
}

func TestParseFullDofile(t *testing.T) {
	df := mustParse(t, `
# a comment
NAME reportgen
VERSION 1.0.0
DESCRIPTION "Monthly report generator for ACME"

ADD bin/ bin/
ADD config/app.conf.tpl config/

TARGET "Install directory" ${HOME}/reportgen
ASK CLIENT_NAME "Company name as it should appear on reports"
ASK PORT "Local port for the web UI" 8080
ASK MODE "Run mode" CHOICE dev|prod

MKDIR output
COPY bin/ bin/
TEMPLATE config/app.conf.tpl config/app.conf
RUN@linux chmod +x bin/reportgen
COPY@windows bin/ bin/
MESSAGE "Done: ${TARGET}"
`)

	if df.Name != "reportgen" || df.Version != "1.0.0" {
		t.Errorf("metadata = %q %q", df.Name, df.Version)
	}
	if df.Description != "Monthly report generator for ACME" {
		t.Errorf("description = %q", df.Description)
	}
	if len(df.Adds) != 2 || df.Adds[0].Dest != "bin/" || df.Adds[0].Sources[0] != "bin/" {
		t.Errorf("adds = %+v", df.Adds)
	}

	if len(df.Variables) != 4 {
		t.Fatalf("variables = %+v", df.Variables)
	}
	tv := df.TargetVariable()
	if tv == nil || tv.Default != "${HOME}/reportgen" || !tv.HasDefault {
		t.Errorf("target var = %+v", tv)
	}
	if v := df.Variables[1]; v.Name != "CLIENT_NAME" || v.HasDefault {
		t.Errorf("CLIENT_NAME = %+v", v)
	}
	if v := df.Variables[2]; v.Default != "8080" || !v.HasDefault {
		t.Errorf("PORT = %+v", v)
	}
	if v := df.Variables[3]; len(v.Choices) != 2 || v.Choices[0] != "dev" || v.Default != "dev" {
		t.Errorf("MODE = %+v", v)
	}

	wantSteps := []struct {
		typ      StepType
		platform string
	}{
		{StepMkdir, ""}, {StepCopy, ""}, {StepTemplate, ""},
		{StepRun, "linux"}, {StepCopy, "windows"}, {StepMessage, ""},
	}
	if len(df.Steps) != len(wantSteps) {
		t.Fatalf("steps = %+v", df.Steps)
	}
	for i, w := range wantSteps {
		if df.Steps[i].Type != w.typ || df.Steps[i].Platform != w.platform {
			t.Errorf("step %d = %+v, want %+v", i, df.Steps[i], w)
		}
	}
	if got := df.Steps[3].Args[0]; got != "chmod +x bin/reportgen" {
		t.Errorf("RUN raw arg = %q", got)
	}
}

func TestLineContinuation(t *testing.T) {
	df := mustParse(t, "NAME x\nVERSION 1\nADD a \\\n  b \\\n  dst/\n")
	if len(df.Adds) != 1 || len(df.Adds[0].Sources) != 2 || df.Adds[0].Dest != "dst/" {
		t.Fatalf("adds = %+v", df.Adds)
	}
	if df.Adds[0].Line != 3 {
		t.Errorf("continuation line = %d, want 3", df.Adds[0].Line)
	}
}

func TestDirectivesAreCaseInsensitive(t *testing.T) {
	df := mustParse(t, "name x\nVersion 1\nmkdir out\nrun@LINUX echo hi\n")
	if df.Name != "x" || len(df.Steps) != 2 || df.Steps[1].Platform != "linux" {
		t.Fatalf("df = %+v", df)
	}
}

func TestQuoting(t *testing.T) {
	df := mustParse(t, `NAME x
VERSION 1
ASK A "a \"quoted\" prompt" "default with spaces"
`)
	v := df.Variables[0]
	if v.Prompt != `a "quoted" prompt` || v.Default != "default with spaces" {
		t.Fatalf("v = %+v", v)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantLine string
		wantMsg  string
	}{
		{"unknown directive", "NAME x\nFROBNICATE y\n", ":2:", "unknown directive"},
		{"undeclared variable", "NAME x\nMESSAGE \"${NOPE}\"\n", ":2:", "undeclared variable ${NOPE}"},
		{"undeclared in default", "NAME x\nASK A \"q\" ${NOPE}\n", ":2:", "undeclared variable ${NOPE}"},
		{"duplicate ask", "ASK A \"q\"\n\nASK A \"q2\"\n", ":3:", "already declared at line 1"},
		{"duplicate target", "TARGET \"q\"\nTARGET \"q2\"\n", ":2:", "duplicate TARGET"},
		{"ask target", "ASK TARGET \"q\"\n", ":1:", "TARGET directive"},
		{"ask builtin", "ASK OS \"q\"\n", ":1:", "built-in"},
		{"bad platform", "RUN@plan9 make\n", ":1:", "unknown platform"},
		{"platform on mkdir", "MKDIR@linux x\n", ":1:", "only allowed on COPY, RUN and SAVE"},
		{"add arity", "ADD onlyone\n", ":1:", "ADD requires"},
		{"template arity", "TEMPLATE a b c\n", ":1:", "TEMPLATE requires"},
		{"empty run", "RUN\n", ":1:", "RUN requires"},
		{"bad choice", "ASK A \"q\" CHOICE\n", ":1:", "CHOICE requires"},
		{"unterminated quote", "MESSAGE \"oops\n", ":1:", "unterminated"},
		{"bad var name", "ASK 1BAD \"q\"\n", ":1:", "invalid variable name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse(t, tc.src)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.wantLine) || !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("error %q, want line %q and message %q", err, tc.wantLine, tc.wantMsg)
			}
		})
	}
}

func TestParseStageBlock(t *testing.T) {
	df := mustParse(t, `NAME x
VERSION 1
STAGE build
  COPY tools/ tools/
  RUN ./gen --out dist/
  SAVE@linux dist/ www/
ENDSTAGE
MESSAGE "done"
`)
	want := []struct {
		typ      StepType
		platform string
	}{
		{StepStage, ""}, {StepCopy, ""}, {StepRun, ""},
		{StepSave, "linux"}, {StepEndStage, ""}, {StepMessage, ""},
	}
	if len(df.Steps) != len(want) {
		t.Fatalf("steps = %+v", df.Steps)
	}
	for i, w := range want {
		if df.Steps[i].Type != w.typ || df.Steps[i].Platform != w.platform {
			t.Errorf("step %d = %+v, want %+v", i, df.Steps[i], w)
		}
	}
	if got := df.Steps[0].Args; len(got) != 1 || got[0] != "build" {
		t.Errorf("stage name = %v", got)
	}
	if got := df.Steps[4].Args; len(got) != 0 {
		t.Errorf("ENDSTAGE args = %v, want none", got)
	}
}

func TestStageVariableIsScoped(t *testing.T) {
	if _, err := parse(t, "NAME x\nSTAGE\nRUN echo ${STAGE}\nENDSTAGE\n"); err != nil {
		t.Fatalf("${STAGE} inside a block rejected: %v", err)
	}
	_, err := parse(t, "NAME x\nSTAGE\nENDSTAGE\nMESSAGE \"${STAGE}\"\n")
	if err == nil || !strings.Contains(err.Error(), ":4:") ||
		!strings.Contains(err.Error(), "only available inside a STAGE block") {
		t.Fatalf("${STAGE} outside a block: %v", err)
	}
}

func TestStageErrors(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantLine string
		wantMsg  string
	}{
		{"nested stage", "STAGE\nSTAGE\nENDSTAGE\nENDSTAGE\n", ":2:", "cannot be nested"},
		{"endstage alone", "NAME x\nENDSTAGE\n", ":2:", "without a matching STAGE"},
		{"unclosed stage", "NAME x\nSTAGE build\nRUN echo hi\n", ":2:", "never closed"},
		{"save outside stage", "NAME x\nSAVE a b\n", ":2:", "only allowed inside a STAGE block"},
		{"save arity", "STAGE\nSAVE only\nENDSTAGE\n", ":2:", "SAVE requires"},
		{"endstage args", "STAGE\nENDSTAGE now\n", ":2:", "ENDSTAGE requires"},
		{"stage too many args", "STAGE a b\nENDSTAGE\n", ":1:", "STAGE requires"},
		{"platform on stage", "STAGE@linux\nENDSTAGE\n", ":1:", "only allowed on COPY, RUN and SAVE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse(t, tc.src)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.wantLine) || !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("error %q, want line %q and message %q", err, tc.wantLine, tc.wantMsg)
			}
		})
	}
}

func TestBuiltinsNeedNoDeclaration(t *testing.T) {
	if _, err := parse(t, "NAME x\nMESSAGE \"${TARGET} ${OS} ${HOME}\"\n"); err != nil {
		t.Fatalf("builtins rejected: %v", err)
	}
}
