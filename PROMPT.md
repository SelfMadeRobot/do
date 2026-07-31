# Agent Prompt: Build the `do` tool

You are to build a complete, working command-line tool in **Go** called `do`. Read this entire spec before writing code.

## Mission

`do` lets a developer package a project's deliverables into a single portable image file (a tar archive, similar in spirit to a Docker image), and lets a non-technical recipient install that image on their own machine with minimal input.

The workflow it must enable:

1. The developer writes a `Dofile` (a Dockerfile-like text file) describing what goes into the image and how it gets installed.
2. The developer runs `do build -t myapp:1.0 .` → produces `myapp-1.0.tar`.
3. The developer sends the client two things: the `.tar` file and a `do` executable for the client's OS.
4. The client runs `do install myapp-1.0.tar`. The tool interactively asks a few questions (install location, names, ports, etc.), then copies files and runs install commands. No Docker, no daemon, no runtime — after install, the files simply live on the client's filesystem.

This is **not** a container tool. There is no isolation, no layers, no registry, no image execution. An image is just: packed files + a manifest describing install-time steps.

## The two phases — critical design point

Unlike Docker, `do` has two clearly separated phases, and every Dofile directive belongs to exactly one:

- **Build phase** (developer's machine): collects files from the build context into the image archive, records metadata.
- **Install phase** (client's machine): asks the user for input values, then replays install steps (copy files out of the image to their destination, run commands, substitute variables into config files).

The build step does **not** execute install-phase directives; it validates them and serializes them into the image's manifest. The install step executes them in order.

## Dofile syntax

Line-oriented, Dockerfile-flavored: `DIRECTIVE args...`, `#` comments, `\` line continuation. Case-insensitive directives, conventionally uppercase. Implement these directives:

### Metadata
- `NAME myapp` — image name (overridable by `-t`).
- `VERSION 1.2.0`
- `DESCRIPTION "text"` — shown to the client before install.

### Build phase
- `ADD <src>... <dst>` — copy files/dirs from the build context into the image's internal file tree at `<dst>`. Support glob patterns. Respect a `.doignore` file (gitignore-style) in the context.

### Install-phase: user input
- `ASK VARNAME "Question shown to the user" [default value]` — at install time, prompt the user; the answer becomes variable `VARNAME`.
- `ASK VARNAME "Question" CHOICE a|b|c` — constrained choice.
- `TARGET "Where should <name> be installed?" [default]` — sugar for the special `TARGET` variable: the install root directory. Every relative install path resolves against it. If no `TARGET` directive exists, still prompt for it with a sensible default.
- Variables are referenced anywhere in install-phase args as `${VARNAME}`. Built-ins available without asking: `${TARGET}`, `${OS}` (windows/linux/darwin), `${HOME}`.

### Install-phase: actions (executed in file order)
- `COPY <image-src>... <dst>` — copy from the image's packed tree to the client filesystem. Relative `<dst>` is under `${TARGET}`. Creates parent dirs. Preserves file modes on Unix.
- `RUN <command>` — run a shell command on the client machine (`sh -c` on Unix, `cmd /C` on Windows), working directory `${TARGET}`, with all variables also exported into the environment. Stream output to the user. A non-zero exit aborts the install with a clear error.
- `RUN@linux`, `RUN@darwin`, `RUN@windows` (same suffix allowed on `COPY`) — platform-conditional variants, skipped silently on other platforms.
- `MKDIR <path>` — create directory (and parents).
- `TEMPLATE <image-src> <dst>` — like COPY but substitutes `${VAR}` placeholders in the file's text content with install-time values. This is how config files get personalized (e.g. a config containing `port=${PORT}`).
- `MESSAGE "text"` — print a message to the client (variables substituted). Useful as the final "you're done, run X to start" note.

Reject unknown directives at build time with a line-numbered error. Also error at build time on any `${VAR}` reference to a variable that is neither built-in nor declared by `ASK`/`TARGET`.

### Example Dofile (make this work end-to-end and ship it in `examples/`)

```dockerfile
NAME reportgen
VERSION 1.0.0
DESCRIPTION "Monthly report generator for ACME"

ADD bin/ bin/
ADD config/app.conf.tpl config/
ADD docs/ docs/

TARGET "Install directory" ${HOME}/reportgen
ASK CLIENT_NAME "Company name as it should appear on reports"
ASK PORT "Local port for the web UI" 8080

MKDIR output
COPY bin/ bin/
COPY docs/ docs/
TEMPLATE config/app.conf.tpl config/app.conf
RUN@linux chmod +x bin/reportgen
MESSAGE "Installed. Start it with: ${TARGET}/bin/reportgen --config config/app.conf"
```

## Image format

A plain tar (optionally gzip: `-z` flag → `.tar.gz`) containing:

- `manifest.json` — format version, name, version, description, build timestamp, the ordered list of install steps (as structured data, not raw Dofile text), the declared variables with prompts/defaults/choices, and per-file metadata (path, mode, size, sha256).
- `files/...` — the packed file tree from `ADD`.

At install time, verify each file's sha256 against the manifest before/while extracting; abort on mismatch. Refuse manifests with a newer format version than the binary understands, with a message telling the user to update `do`.

## CLI

Use `spf13/cobra` (or stdlib `flag` with subcommands if you prefer — your call, but keep dependencies minimal).

- `do build [context-dir]` — flags: `-f` Dofile path (default `<context>/Dofile`), `-t name:version`, `-o` output path (default `<name>-<version>.tar`), `-z` gzip.
- `do install <image.tar>` — flags: `--target` (pre-answer TARGET), `--set VAR=value` (repeatable, pre-answers ASKs — enables scripted/non-interactive installs), `--yes` (accept all defaults for unanswered variables; error if a variable has no default), `--dry-run` (print the resolved step list, touch nothing).
- `do inspect <image.tar>` — print name, version, description, variables, install steps, file list.
- `do version`

Install UX matters — the person running it is non-technical: show the image name/version/description first, ask the questions one by one with defaults shown (Enter accepts default), then show a short summary of what will happen ("install to /home/x/reportgen, 3 steps") and ask for confirmation before touching anything. Clear, friendly errors — never a raw Go panic.

If an install step fails partway, tell the user exactly which step failed and that files already placed in `${TARGET}` were left behind (best-effort cleanup of files the installer created is a bonus, not required).

## Engineering requirements

- Go 1.22+, modules. Standard library for tar/gzip/sha256/templating (`os/exec`, `archive/tar`, etc.). Keep third-party deps to cobra at most.
- Must compile for linux/amd64, darwin/amd64, darwin/arm64, windows/amd64. Provide a `Makefile` (or `build.sh`) with a `release` target that cross-compiles all four.
- Handle Windows path separators correctly: paths inside the image are always `/`-separated; convert on extraction.
- Suggested layout: `main.go`, `cmd/` (CLI wiring), `internal/dofile/` (parser + validation), `internal/image/` (pack/unpack/manifest), `internal/install/` (executor, prompting). Adjust as you see fit, but keep parsing, packing, and installing in separately testable packages.
- Tests: unit tests for the Dofile parser (valid directives, errors with line numbers, variable validation), the manifest round-trip (build a tree → pack → unpack → compare hashes), and variable substitution. An end-to-end test that builds the example image and installs it into a temp dir with `--yes --set` answers.
- A `README.md` documenting: the workflow, full Dofile reference, CLI reference, and how to cross-compile the binary you send to clients.

## Acceptance criteria

1. `go build ./...` and `go test ./...` pass.
2. From `examples/reportgen/`, `do build .` produces a tar; `do inspect` shows its contents; `do install --target /tmp/x --set CLIENT_NAME=ACME --set PORT=9090 --yes reportgen-1.0.0.tar` results in the expected file tree with the template substituted, and `--dry-run` touches nothing.
3. Building with a Dofile that references an undeclared `${VAR}` or an unknown directive fails with a line-numbered error.

Work autonomously: where this spec is silent, make the choice a pragmatic Go developer would make and note it in the README. Do not add features beyond this spec (no registries, no layers, no uninstall) — a small tool that fully works beats a large one that half works.
