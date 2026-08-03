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

func TestParseConditionals(t *testing.T) {
	df := mustParse(t, `NAME x
ASK WANT "Install extras?" CONFIRM
ASK MODE "Mode" CHOICE dev|prod
IF ${WANT}
  STAGE build
    IF ${MODE} == prod
      RUN ./build --release
    ENDIF
    SAVE out/ www/
  ENDSTAGE
ENDIF
`)
	want := []StepType{
		StepIf, StepStage, StepIf, StepRun, StepEndIf, StepSave, StepEndStage, StepEndIf,
	}
	if len(df.Steps) != len(want) {
		t.Fatalf("steps = %+v", df.Steps)
	}
	for i, w := range want {
		if df.Steps[i].Type != w {
			t.Errorf("step %d = %s, want %s", i, df.Steps[i].Type, w)
		}
	}
	if got := df.Steps[2].Args; len(got) != 3 || got[1] != "==" {
		t.Errorf("nested condition args = %v", got)
	}
}

func TestParseConfirmVariable(t *testing.T) {
	df := mustParse(t, `NAME x
ASK A "Default yes?" CONFIRM
ASK B "Explicit no?" CONFIRM no
ASK C "Explicit yes?" CONFIRM true
`)
	cases := []struct {
		name string
		def  string
	}{{"A", "yes"}, {"B", "no"}, {"C", "yes"}}
	for i, tc := range cases {
		v := df.Variables[i]
		if v.Name != tc.name || !v.IsConfirm || !v.HasDefault || v.Default != tc.def {
			t.Errorf("variable %d = %+v, want %s default %q", i, v, tc.name, tc.def)
		}
	}
}

func TestAskInsideIfRecordsCondition(t *testing.T) {
	df := mustParse(t, `NAME x
ASK GEN "Generate?" CONFIRM yes
ASK MODE "Mode" CHOICE dev|prod
IF ${GEN}
  ASK PASS "Password"
  IF ${MODE} == prod
    ASK STRENGTH "Key strength" 4096
  ENDIF
ENDIF
ASK ALWAYS "Always asked"
`)
	byName := map[string]Variable{}
	for _, v := range df.Variables {
		byName[v.Name] = v
	}
	if got := byName["GEN"].Conditions; len(got) != 0 {
		t.Errorf("GEN conditions = %v, want none", got)
	}
	if got := byName["ALWAYS"].Conditions; len(got) != 0 {
		t.Errorf("ALWAYS conditions = %v, want none", got)
	}
	pass := byName["PASS"].Conditions
	if len(pass) != 1 || len(pass[0]) != 1 || pass[0][0] != "${GEN}" {
		t.Errorf("PASS conditions = %v", pass)
	}
	strength := byName["STRENGTH"].Conditions
	if len(strength) != 2 || strength[0][0] != "${GEN}" || strength[1][0] != "${MODE}" {
		t.Errorf("STRENGTH conditions = %v, want both enclosing conditions", strength)
	}
}

func TestConditionalDeclarationErrors(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantLine string
		wantMsg  string
	}{
		{"forward reference", "NAME x\nIF ${LATER}\nASK A \"q\"\nENDIF\nASK LATER \"q\" CONFIRM\n",
			":3:", "not answered yet"},
		{"target inside if", "NAME x\nIF ${OS} == linux\nTARGET \"where\" /tmp/x\nENDIF\n",
			":3:", "TARGET cannot be inside an IF block"},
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

func TestConditionalErrors(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantLine string
		wantMsg  string
	}{
		{"unclosed if", "NAME x\nIF ${OS}\nMESSAGE \"hi\"\n", ":2:", "never closed"},
		{"endif alone", "NAME x\nENDIF\n", ":2:", "ENDIF without a matching IF"},
		{"crossed blocks", "NAME x\nIF ${OS}\nSTAGE\nENDIF\nENDSTAGE\n", ":4:", "still open"},
		{"crossed blocks reversed", "NAME x\nSTAGE\nIF ${OS}\nENDSTAGE\nENDIF\n", ":4:", "still open"},
		{"malformed condition", "NAME x\nIF ${OS} =? linux\nENDIF\n", ":2:", "malformed condition"},
		{"empty condition", "NAME x\nIF\nENDIF\n", ":2:", "IF requires"},
		{"stage in condition", "NAME x\nSTAGE\nIF ${STAGE}\nENDIF\nENDSTAGE\n", ":3:", "cannot use ${STAGE}"},
		{"undeclared in condition", "NAME x\nIF ${NOPE}\nENDIF\n", ":2:", "undeclared variable"},
		{"confirm arity", "NAME x\nASK A \"q\" CONFIRM yes no\n", ":2:", "CONFIRM takes at most"},
		{"endif args", "NAME x\nIF ${OS}\nENDIF now\n", ":3:", "ENDIF requires"},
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
