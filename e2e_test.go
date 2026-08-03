package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/SelfMadeRobot/dothing/cmd"
)

// runCLI executes the dothing CLI in-process and returns its combined output.
func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func mustRunCLI(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runCLI(t, args...)
	if err != nil {
		t.Fatalf("dothing %s failed: %v\noutput:\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func TestEndToEnd(t *testing.T) {
	example := filepath.Join("examples", "reportgen")
	tarPath := filepath.Join(t.TempDir(), "reportgen-1.0.0.tar")

	mustRunCLI(t, "build", "-o", tarPath, example)

	inspect := mustRunCLI(t, "inspect", tarPath)
	for _, want := range []string{
		"Name:        reportgen",
		"Version:     1.0.0",
		"Monthly report generator for ACME",
		"CLIENT_NAME",
		"TEMPLATE config/app.conf.tpl config/app.conf",
		"bin/reportgen",
	} {
		if !strings.Contains(inspect, want) {
			t.Errorf("inspect output missing %q:\n%s", want, inspect)
		}
	}

	target := filepath.Join(t.TempDir(), "installed")

	// Dry run: prints the plan, touches nothing.
	dry := mustRunCLI(t, "install", "--target", target,
		"--set", "CLIENT_NAME=ACME", "--set", "PORT=9090", "--yes", "--dry-run", tarPath)
	if !strings.Contains(dry, "MKDIR") || !strings.Contains(dry, "nothing was installed") {
		t.Errorf("dry-run output:\n%s", dry)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("dry run touched the target directory")
	}

	// Real install.
	out := mustRunCLI(t, "install", "--target", target,
		"--set", "CLIENT_NAME=ACME", "--set", "PORT=9090", "--yes", tarPath)
	if !strings.Contains(out, "installed to") {
		t.Errorf("install output:\n%s", out)
	}

	conf, err := os.ReadFile(filepath.Join(target, "config", "app.conf"))
	if err != nil {
		t.Fatalf("app.conf missing: %v", err)
	}
	for _, want := range []string{
		"client_name=ACME",
		"port=9090",
		"install_dir=" + target,
		"os=" + runtime.GOOS,
	} {
		if !strings.Contains(string(conf), want) {
			t.Errorf("app.conf missing %q:\n%s", want, conf)
		}
	}
	if strings.Contains(string(conf), "${") {
		t.Errorf("app.conf still has unsubstituted variables:\n%s", conf)
	}

	for _, p := range []string{
		filepath.Join("bin", "reportgen"),
		filepath.Join("docs", "README.txt"),
	} {
		if _, err := os.Stat(filepath.Join(target, p)); err != nil {
			t.Errorf("expected installed file %s: %v", p, err)
		}
	}
	info, err := os.Stat(filepath.Join(target, "output"))
	if err != nil || !info.IsDir() {
		t.Errorf("expected output/ directory: %v", err)
	}
	if runtime.GOOS == "linux" {
		info, err := os.Stat(filepath.Join(target, "bin", "reportgen"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("bin/reportgen is not executable after RUN@linux chmod")
		}
	}
}

func TestEndToEndStage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sitegen example renders with a shell script")
	}
	example := filepath.Join("examples", "sitegen")
	tarPath := filepath.Join(t.TempDir(), "sitegen-1.0.0.tar")

	mustRunCLI(t, "build", "-o", tarPath, example)

	// Stages need format 2 and IF blocks 3; the question declared inside an
	// IF block in this example pushes it to 4.
	inspect := mustRunCLI(t, "inspect", tarPath)
	if !strings.Contains(inspect, "Format:      4") {
		t.Errorf("expected format 4 for an image with a conditional question:\n%s", inspect)
	}
	for _, want := range []string{"STAGE build", "SAVE out/ www/", "ENDSTAGE"} {
		if !strings.Contains(inspect, want) {
			t.Errorf("inspect missing %q:\n%s", want, inspect)
		}
	}

	target := filepath.Join(t.TempDir(), "site")
	mustRunCLI(t, "install", "--target", target,
		"--set", "SITE_NAME=ACME Docs", "--set", "PORT=9000", "--yes", tarPath)

	// SAVE retrieved the generated page out of the stage.
	page, err := os.ReadFile(filepath.Join(target, "www", "index.html"))
	if err != nil {
		t.Fatalf("generated page missing: %v", err)
	}
	for _, want := range []string{"<!doctype html>", "<title>ACME Docs</title>", target} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page missing %q:\n%s", want, page)
		}
	}

	// Scratch files used only inside the stage must not reach the target.
	for _, p := range []string{"tools", "index.html.tpl", "out"} {
		if _, err := os.Stat(filepath.Join(target, p)); !os.IsNotExist(err) {
			t.Errorf("stage-only path %q leaked into the target", p)
		}
	}

	// Steps after ENDSTAGE resolve against the target again.
	conf, err := os.ReadFile(filepath.Join(target, "site.conf"))
	if err != nil {
		t.Fatalf("site.conf missing: %v", err)
	}
	if !strings.Contains(string(conf), "port=9000") {
		t.Errorf("site.conf:\n%s", conf)
	}

	// The stage directory is gone once the install finishes.
	leftovers, _ := filepath.Glob(filepath.Join(os.TempDir(), "dothing-stage-*"))
	if len(leftovers) > 0 {
		t.Errorf("stage directories left behind: %v", leftovers)
	}
}

// The sitegen example has an optional RUN (MINIFY, default yes) inside a stage
// and an optional whole STAGE (WITH_SAMPLES, default no).
func TestEndToEndConditionalSteps(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sitegen example renders with a shell script")
	}
	tarPath := filepath.Join(t.TempDir(), "sitegen.tar")
	mustRunCLI(t, "build", "-o", tarPath, filepath.Join("examples", "sitegen"))

	install := func(t *testing.T, extra ...string) (string, string) {
		t.Helper()
		target := filepath.Join(t.TempDir(), "site")
		args := append([]string{"install", "--target", target, "--set", "SITE_NAME=Docs", "--yes"}, extra...)
		out := mustRunCLI(t, append(args, tarPath)...)
		return target, out
	}

	t.Run("defaults minify and skip samples", func(t *testing.T) {
		target, out := install(t)
		if !strings.Contains(out, "minify.sh") {
			t.Errorf("expected the optional minify step to run:\n%s", out)
		}
		if strings.Contains(out, "STAGE samples") {
			t.Errorf("samples stage should have been skipped:\n%s", out)
		}
		page, err := os.ReadFile(filepath.Join(target, "www", "index.html"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(page), "\n  ") {
			t.Errorf("page was not minified:\n%s", page)
		}
		if _, err := os.Stat(filepath.Join(target, "www", "samples")); !os.IsNotExist(err) {
			t.Error("samples/ was installed even though WITH_SAMPLES defaults to no")
		}
	})

	t.Run("answers flip both branches", func(t *testing.T) {
		target, out := install(t, "--set", "MINIFY=no", "--set", "WITH_SAMPLES=yes",
			"--set", "SAMPLE_TITLE=Guide")
		if strings.Contains(out, "minify.sh") {
			t.Errorf("minify step should have been skipped:\n%s", out)
		}
		if !strings.Contains(out, "STAGE samples") {
			t.Errorf("expected the optional samples stage to run:\n%s", out)
		}
		page, err := os.ReadFile(filepath.Join(target, "www", "index.html"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(page), "\n  ") {
			t.Errorf("page should not have been minified:\n%s", page)
		}
		if _, err := os.Stat(filepath.Join(target, "www", "samples", "hello.html")); err != nil {
			t.Errorf("expected sample content: %v", err)
		}
	})

	// SAMPLE_TITLE lives inside the WITH_SAMPLES block and has no default, so
	// --yes would fail on it if the question were asked regardless.
	t.Run("questions inside a false block are not asked", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "site")
		out, err := runCLI(t, "install", "--target", target, "--set", "SITE_NAME=Docs",
			"--set", "WITH_SAMPLES=no", "--yes", tarPath)
		if err != nil {
			t.Fatalf("a skipped question should not be required: %v\n%s", err, out)
		}
	})

	t.Run("questions inside a true block are asked", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "site")
		_, err := runCLI(t, "install", "--target", target, "--set", "SITE_NAME=Docs",
			"--set", "WITH_SAMPLES=yes", "--yes", tarPath)
		if err == nil || !strings.Contains(err.Error(), "SAMPLE_TITLE") {
			t.Fatalf("expected SAMPLE_TITLE to be required, got: %v", err)
		}
	})

	// A skipped block must not be counted or listed in the plan.
	t.Run("plan lists only live steps", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "site")
		out := mustRunCLI(t, "install", "--target", target, "--set", "SITE_NAME=Docs",
			"--set", "WITH_SAMPLES=no", "--yes", "--dry-run", tarPath)
		if strings.Contains(out, "IF ") || strings.Contains(out, "ENDIF") {
			t.Errorf("IF markers should not appear in the plan:\n%s", out)
		}
		if strings.Contains(out, "samples.sh") {
			t.Errorf("skipped steps should not appear in the plan:\n%s", out)
		}
	})
}

func TestEndToEndFailures(t *testing.T) {
	t.Run("yes without required value", func(t *testing.T) {
		example := filepath.Join("examples", "reportgen")
		tarPath := filepath.Join(t.TempDir(), "img.tar")
		mustRunCLI(t, "build", "-o", tarPath, example)

		_, err := runCLI(t, "install", "--target", t.TempDir(), "--yes", tarPath)
		if err == nil || !strings.Contains(err.Error(), "CLIENT_NAME") {
			t.Fatalf("expected a CLIENT_NAME error, got: %v", err)
		}
	})

	t.Run("bad dofile", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "Dofile"),
			[]byte("NAME x\nVERSION 1\nEXPLODE now\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := runCLI(t, "build", dir)
		if err == nil || !strings.Contains(err.Error(), ":3:") {
			t.Fatalf("expected a line-numbered error, got: %v", err)
		}
	})

	t.Run("failing run step aborts", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("unix shell step")
		}
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "payload.txt"), []byte("x"), 0o644)
		os.WriteFile(filepath.Join(dir, "Dofile"), []byte(
			"NAME failer\nVERSION 1\nADD payload.txt .\nCOPY payload.txt payload.txt\nRUN exit 7\nMESSAGE \"never\"\n"), 0o644)
		tarPath := filepath.Join(t.TempDir(), "img.tar")
		mustRunCLI(t, "build", "-o", tarPath, dir)

		target := filepath.Join(t.TempDir(), "t")
		out, err := runCLI(t, "install", "--target", target, "--yes", tarPath)
		if err == nil {
			t.Fatalf("install should have failed:\n%s", out)
		}
		if !strings.Contains(err.Error(), "step 2 of 3") || !strings.Contains(err.Error(), "left in place") {
			t.Errorf("failure message = %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(target, "payload.txt")); statErr != nil {
			t.Errorf("earlier step's file should remain: %v", statErr)
		}
	})
}
