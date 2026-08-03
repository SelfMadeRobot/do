# dothing

`dothing` packages a project's deliverables into a single portable **image** file (a plain
tar archive), and installs such images on any machine with a few friendly questions.
No Docker, no daemon, no runtime — after install, the files simply live on the
client's filesystem.

## Workflow

1. **You (the developer)** write a `Dofile` describing what goes into the image and
   how it gets installed.
2. `dothing build -t myapp:1.0 .` → produces `myapp-1.0.tar`.
3. Send the client two things: the `.tar` file and a `dothing` binary for their OS
   (see [Cross-compiling](#cross-compiling-for-clients)).
4. **The client** runs `dothing install myapp-1.0.tar`. The tool shows what the image is,
   asks the Dofile's questions one by one (Enter accepts the suggested default),
   shows a summary, asks for confirmation, then copies files and runs the install
   steps.

There are exactly two phases, and every directive belongs to one of them:

- **Build phase** (your machine): `ADD` collects files from the build context into
  the image; metadata is recorded. Install-phase directives are *validated and
  serialized* into the image's manifest — never executed.
- **Install phase** (client's machine): the recorded steps are replayed in file
  order, with the client's answers substituted for `${VAR}` references.

## Dofile reference

Line-oriented and Dockerfile-flavored: one `DIRECTIVE args...` per line, full-line
`#` comments, `\` at end of line continues onto the next line. Directives are
case-insensitive (conventionally uppercase). Arguments containing spaces must be
double-quoted; `\"` and `\\` escapes work inside quotes.

### Metadata

| Directive | Meaning |
|---|---|
| `NAME myapp` | Image name (overridable with `-t`). |
| `VERSION 1.2.0` | Image version (overridable with `-t name:version`). |
| `DESCRIPTION "text"` | Shown to the client before installing. |

### Build phase

| Directive | Meaning |
|---|---|
| `ADD <src>... <dst>` | Copy files/dirs from the build context into the image tree at `<dst>`. Sources support glob patterns (`*`, `?`, `[...]`). A directory source copies its *contents* under `<dst>` (like Docker). With multiple sources, or a `<dst>` ending in `/`, `<dst>` is treated as a directory. |

A `.doignore` file in the context root excludes files from every `ADD`. It is a
pragmatic gitignore subset: blank lines and `#` comments, `!` negation (last match
wins), patterns containing `/` are anchored to the context root, a trailing `/`
matches directories only, and `*` / `?` / `**` globs are supported.

### Install phase — user input

| Directive | Meaning |
|---|---|
| `ASK VARNAME "Question" [default]` | Prompt the client; the answer becomes `${VARNAME}`. |
| `ASK VARNAME "Question" CHOICE a\|b\|c` | Constrained choice (shown as a select list; the first choice is the default). |
| `ASK VARNAME "Question" CONFIRM [yes\|no]` | Yes/no question, shown as a confirmation prompt. The answer is stored as `yes` or `no`, ready for `IF`. The default is `yes` unless you write `CONFIRM no`. |
| `TARGET "Question" [default]` | Declares the special `TARGET` variable: the install root. Every relative install path resolves under it. If omitted, the client is still asked, with `${HOME}/<name>` as the default. |

Variables are referenced in install-phase arguments as `${VARNAME}`. Built-ins
available without asking: `${TARGET}`, `${OS}` (`linux`/`darwin`/`windows`),
`${HOME}`, and `${STAGE}` (only inside a `STAGE` block — see below).
Referencing a variable that is neither built-in nor declared is a
**build-time error** with a line number, as is any unknown directive.

### Install phase — actions (executed in file order)

| Directive | Meaning |
|---|---|
| `COPY <image-src>... <dst>` | Copy from the image's packed tree to the client filesystem. Relative `<dst>` lands under `${TARGET}`. Parent directories are created; file modes are preserved on Unix. A directory source copies its contents under `<dst>`. |
| `RUN <command>` | Run a shell command (`sh -c` on Unix, `cmd /C` on Windows) with working directory `${TARGET}` and all variables exported into the environment. Output streams to the client. A non-zero exit aborts the install. |
| `RUN@linux` / `RUN@darwin` / `RUN@windows` | Platform-conditional `RUN`, silently skipped elsewhere. The same suffix works on `COPY` and `SAVE`. |
| `MKDIR <path>` | Create a directory (and parents). |
| `TEMPLATE <image-src> <dst>` | Like `COPY` for a single file, but substitutes `${VAR}` placeholders in its text content with install-time values. |
| `MESSAGE "text"` | Print a message to the client (variables substituted). |

### Install phase — optional steps

Wrap anything in an `IF` block to make it depend on an answer. A false block is
skipped whole — it never appears in the plan the client confirms, and never
runs.

| Directive | Meaning |
|---|---|
| `IF <condition>` | Run the steps up to the matching `ENDIF` only when the condition holds. |
| `ENDIF` | Close the block. |

Conditions, evaluated after every question has been answered:

| Form | True when |
|---|---|
| `IF ${VAR}` | `VAR` is not empty and not one of `0`, `n`, `no`, `false`, `off` (case-insensitive). |
| `IF NOT ${VAR}` | The opposite. |
| `IF ${VAR} == value` | The two sides match, ignoring case and surrounding spaces. |
| `IF ${VAR} != value` | They differ. Either side may be a variable, a literal, or a mix. |

`IF` blocks nest, and they compose with `STAGE` blocks in either order: put an
`IF` inside a stage to make one step optional, or a whole stage inside an `IF`
to make the entire build optional. Blocks must be properly nested — crossing
them (`STAGE` … `ENDIF` … `ENDSTAGE`) is a line-numbered build error, as is an
unclosed block or a malformed condition. There is no `ELSE`; use a second block
with the opposite condition.

```dockerfile
ASK GEN_CERTS "Générer les certificats ?" CONFIRM yes
ASK MODE "Environment" CHOICE dev|prod

IF ${GEN_CERTS}
  STAGE cert_gen
    TEMPLATE templates/certscript.ps1.tpl certscript.ps1
    RUN@windows powershell -ExecutionPolicy Bypass -File certscript.ps1
    SAVE certs/ certs/
  ENDSTAGE
ENDIF

STAGE deploy
  COPY scripts/ scripts/
  IF ${MODE} == prod
    RUN@windows powershell -File scripts\harden.ps1
  ENDIF
ENDSTAGE
```

Because conditions are settled before anything is touched, `${STAGE}` cannot
appear in one (no stage directory exists yet) — that is rejected at build time.

#### Optional questions

An `ASK` inside an `IF` block is only *asked* when the block applies, so the
client is not made to answer questions about something they just declined:

```dockerfile
ASK GEN_CERT "Générer les certificats ?" CONFIRM yes

IF ${GEN_CERT}
  ASK CERT_PASS "Mot de passe du certificat"
  ASK YEARS "Durée de validité (en années)" CHOICE 1|2|4

  STAGE cert_gen
    TEMPLATE templates/certscript.ps1.tpl certscript.ps1
    RUN@windows powershell -ExecutionPolicy Bypass -File certscript.ps1
    SAVE certs/ certs/
  ENDSTAGE
ENDIF
```

Answer *no* and `CERT_PASS`/`YEARS` are never asked — including under `--yes`,
where a question with no default would otherwise abort the install. A skipped
question falls back to its default (or empty), and `--set` for one is accepted
and ignored rather than reported as unknown.

Questions are answered in file order, so a condition may only use answers
collected above it; referring to a question asked later is a build error.
`TARGET` cannot be placed inside an `IF` block, since the install directory is
always needed.

### Install phase — temporary stages

Sometimes the thing you want to install has to be *produced* on the client
machine first: render templates, run a generator, then keep only the result.
A `STAGE` block gives you a scratch directory for exactly that.

| Directive | Meaning |
|---|---|
| `STAGE [name]` | Open a temporary directory. Until the matching `ENDSTAGE`, relative `COPY`/`TEMPLATE`/`MKDIR` destinations land **in the stage** instead of `${TARGET}`, and `RUN`'s working directory is the stage. The optional name is cosmetic (it shows up in step listings). |
| `ENDSTAGE` | Close the block and **delete** the stage directory. Anything not `SAVE`d is discarded. |
| `SAVE <stage-src>... <dst>` | Copy results out of the stage into `${TARGET}`. Sources are stage-relative and may use globs; a directory source copies its contents, like `COPY`. Relative `<dst>` always resolves under `${TARGET}`, never the stage. Only valid inside a block. |

Inside a block, `${STAGE}` holds the absolute path of the scratch directory, and
it is exported to `RUN` commands. You can still write to the final location
explicitly with `${TARGET}/...` or an absolute path.

Blocks cannot be nested, an unclosed `STAGE` is a build-time error, and `SAVE`
or `${STAGE}` outside a block is rejected at build time with a line number.

```dockerfile
ADD tools/ tools/
ADD templates/ templates/

TARGET "Install directory" ${HOME}/sitegen
ASK SITE_NAME "Site title"

STAGE build
  COPY tools/ tools/                                  # image -> stage
  TEMPLATE templates/index.html.tpl index.html.tpl    # substituted into the stage
  RUN@linux sh tools/render.sh index.html.tpl out/index.html
  SAVE out/ www/                                      # stage -> ${TARGET}/www
ENDSTAGE

MESSAGE "Site built into ${TARGET}/www"
```

The generator, its inputs and its intermediate files never touch the client's
install directory — only `www/` survives. A full working version is in
[examples/sitegen](examples/sitegen/).

If a step inside a block fails, the stage directory is **kept** and its path
printed, so you can inspect what the generator actually produced.

Images are stamped with the lowest manifest format they need — `1` normally,
`2` for stages, `3` for conditions or `CONFIRM` questions, `4` for questions
declared inside an `IF` block — so a simple image stays installable by older
`dothing` binaries.

### Example

See [examples/reportgen](examples/reportgen/):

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

Try it:

```console
$ cd examples/reportgen
$ dothing build .
$ dothing inspect reportgen-1.0.0.tar
$ dothing install reportgen-1.0.0.tar                 # interactive
$ dothing install --target /tmp/x --set CLIENT_NAME=ACME --set PORT=9090 --yes \
      reportgen-1.0.0.tar                        # scripted
```

## CLI reference

### `dothing build [context-dir]`

| Flag | Meaning |
|---|---|
| `-f <path>` | Dofile path (default `<context>/Dofile`). |
| `-t name[:version]` | Override `NAME` (and `VERSION`). |
| `-o <path>` | Output path (default `<name>-<version>.tar`, or `.tar.gz` with `-z`). |
| `-z` | Gzip-compress the image. |

### `dothing install <image.tar>`

| Flag | Meaning |
|---|---|
| `--target <dir>` | Pre-answer the `TARGET` question. |
| `--set VAR=value` | Pre-answer a question (repeatable). Enables scripted installs. |
| `--yes` | Accept defaults for all unanswered questions and skip the confirmation. Errors if a question has no default. |
| `--dry-run` | Resolve everything and print the step list; touch nothing. |

Every file is sha256-verified against the manifest before install steps run;
a corrupted image aborts before anything is written. If a step fails partway, the
error names the failing step, and files already placed under `${TARGET}` are left
in place. Images built by a newer `dothing` (higher manifest format version) are
refused with a message to update the binary.

### `dothing inspect <image.tar>` / `dothing version`

`inspect` prints the image's name, version, description, variables, install steps
and file list. `version` prints the binary version and platform.

## Image format

A plain tar (optionally gzipped — detected by content, not extension) containing:

- `manifest.json` — format version (`1`; `2` when the image uses stages, `3`
  for conditions or CONFIRM questions, `4` for questions declared inside an IF
  block), name, version, description,
  build timestamp, declared variables (prompt/default/choices), the ordered install
  steps as structured data, and per-file `path`/`mode`/`size`/`sha256`.
- `files/...` — the packed tree from `ADD`, always with `/`-separated paths
  (converted to native separators on extraction).

## Installing globally

```console
$ go install .                     # → ~/go/bin/dothing (make sure ~/go/bin is in PATH)
```

or system-wide:

```console
$ make build && sudo install -m755 dothing /usr/local/bin/dothing
```

## Cross-compiling for clients

The binary you send to a client must match *their* OS. From this repo:

```console
$ make release        # builds all four into dist/
dist/dothing-linux-amd64
dist/dothing-darwin-amd64
dist/dothing-darwin-arm64
dist/dothing-windows-amd64.exe
```

Or by hand for a single platform:

```console
$ GOOS=windows GOARCH=amd64 go build -o dothing.exe .
```

## Development

```console
$ make build   # build ./dothing
$ make test    # go test ./...
```

Layout: [cmd/](cmd/) (CLI wiring), [internal/dofile/](internal/dofile/) (parser +
validation), [internal/image/](internal/image/) (manifest, pack, unpack),
[internal/install/](internal/install/) (variable resolution, prompting, executor),
[internal/cond/](internal/cond/) (IF conditions),
[examples/reportgen/](examples/reportgen/) and [examples/sitegen/](examples/sitegen/)
(working examples — the second uses `STAGE` blocks and optional steps),
[e2e_test.go](e2e_test.go) (build → inspect → install end-to-end test).

## Design notes (choices where the spec was open)

- **Dependencies:** `spf13/cobra` for the CLI, `charmbracelet/huh` + `lipgloss` for
  the interactive install experience (styled prompts, select lists, confirmation).
- **`--yes` also skips the final confirmation** so scripted installs never hang.
- **Later `ADD`s win** when two ADDs place the same image path.
- **Symlinks in the build context are an error** — images contain regular files
  only, and extraction rejects absolute or `..` paths (zip-slip protection).
- **Empty directories are not packed**; use `MKDIR` at install time instead.
- **`TEMPLATE` content:** declared and built-in `${VAR}`s are substituted; unknown
  `${...}` tokens in file *content* are left untouched (build-time validation only
  covers Dofile arguments). In `RUN` commands, `${VAR}` is substituted by `dothing`
  before the shell sees it — for *shell* environment expansion use unbraced `$VAR`
  (all variables are exported into the command's environment).
- **Full-line comments only** — a trailing `# ...` on a directive line is kept as
  argument text, so shell commands containing `#` work.
- **Existing files are overwritten** by `COPY`/`TEMPLATE`/`SAVE`, and anything the
  image does not install is left untouched — so re-installing works as an upgrade.
  An overwritten file keeps its original permissions; only newly created files get
  the mode recorded in the manifest.
- **Stages are separate temp directories** (not inside `${TARGET}`), removed at
  `ENDSTAGE`, but deliberately kept when a step fails so the failure can be
  debugged. `SAVE` refuses symlinks and sources that resolve outside the stage.
- **`RUN` command lines reach the shell verbatim on both platforms.** On Windows
  the line is handed to `cmd /c` through `SysProcAttr.CmdLine` rather than being
  rebuilt from arguments: Go would otherwise escape embedded quotes as `\"`,
  which `cmd.exe` does not understand, splitting quoted paths that contain
  spaces (`"C:\Program Files\..."`) into several arguments. Write `RUN` lines
  exactly as you would type them in `cmd` or `sh`.
