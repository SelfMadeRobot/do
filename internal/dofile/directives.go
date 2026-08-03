// Package dofile parses and validates Dofiles: line-oriented,
// Dockerfile-flavored build/install descriptions.
package dofile

// StepType identifies an install-phase action.
type StepType string

const (
	StepCopy     StepType = "copy"
	StepRun      StepType = "run"
	StepMkdir    StepType = "mkdir"
	StepTemplate StepType = "template"
	StepMessage  StepType = "message"
	StepStage    StepType = "stage"
	StepEndStage StepType = "endstage"
	StepSave     StepType = "save"
	StepIf       StepType = "if"
	StepEndIf    StepType = "endif"
)

// Builtin variables available in install-phase args without an ASK.
// STAGE only resolves inside a STAGE block.
var Builtins = []string{"TARGET", "OS", "HOME", "STAGE"}

// ValidPlatforms are the accepted @suffix values on COPY/RUN.
var ValidPlatforms = []string{"linux", "darwin", "windows"}

// Variable is a value the installer must obtain from the user (or defaults).
type Variable struct {
	Name       string
	Prompt     string
	Default    string
	HasDefault bool
	Choices    []string
	IsTarget   bool
	IsConfirm  bool // yes/no question, asked with a confirmation prompt
	// Conditions are the enclosing IF conditions, outermost first. The
	// question is only asked when all of them hold.
	Conditions [][]string
	Line       int
}

// AddStep is a build-phase ADD: glob sources from the context into the image tree.
type AddStep struct {
	Sources []string
	Dest    string
	Line    int
}

// InstallStep is one install-phase action, executed in file order.
//
// Args by type:
//
//	copy:     src..., dst
//	run:      command (single raw string)
//	mkdir:    path
//	template: src, dst
//	message:  text
//	stage:    optional name
//	endstage: none
//	save:     stage-src..., dst
//	if:       condition tokens (see internal/cond)
//	endif:    none
type InstallStep struct {
	Type     StepType
	Platform string // "", "linux", "darwin" or "windows"
	Args     []string
	Line     int
}

// Dofile is the parsed, validated form of a Dofile.
type Dofile struct {
	Name        string
	Version     string
	Description string
	Adds        []AddStep
	Variables   []Variable
	Steps       []InstallStep
}

// TargetVariable returns the declared TARGET variable, if any.
func (d *Dofile) TargetVariable() *Variable {
	for i := range d.Variables {
		if d.Variables[i].IsTarget {
			return &d.Variables[i]
		}
	}
	return nil
}
