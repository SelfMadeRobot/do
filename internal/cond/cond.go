// Package cond implements IF conditions: the shape check used when building
// an image, and the evaluation used when installing one.
package cond

import (
	"fmt"
	"strings"
)

// Operators accepted between the two sides of a condition.
const (
	OpEqual    = "=="
	OpNotEqual = "!="
)

// Negation keyword, matched case-insensitively.
const notKeyword = "NOT"

// Usage describes the accepted forms, for error messages.
const Usage = `IF ${VAR}, IF NOT ${VAR}, IF <a> == <b> or IF <a> != <b>`

// Validate reports whether args form a condition dothing can evaluate.
// It is called at build time, on the unsubstituted arguments.
func Validate(args []string) error {
	if _, err := shape(args); err != nil {
		return err
	}
	return nil
}

// Eval evaluates a condition whose arguments have already had their variables
// substituted.
func Eval(args []string) (bool, error) {
	s, err := shape(args)
	if err != nil {
		return false, err
	}
	switch s.op {
	case OpEqual:
		return equal(s.left, s.right), nil
	case OpNotEqual:
		return !equal(s.left, s.right), nil
	}
	if s.negated {
		return !Truthy(s.left), nil
	}
	return Truthy(s.left), nil
}

// Truthy interprets a value as a yes/no answer. Empty and the usual negative
// spellings are false; anything else is true.
func Truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "0", "n", "no", "false", "off":
		return false
	}
	return true
}

// Normalize turns any accepted yes/no spelling into "yes" or "no".
func Normalize(s string) string {
	if Truthy(s) {
		return "yes"
	}
	return "no"
}

type parsed struct {
	left, right string
	op          string
	negated     bool
}

func shape(args []string) (parsed, error) {
	switch {
	case len(args) == 1:
		return parsed{left: args[0]}, nil
	case len(args) == 2 && strings.EqualFold(args[0], notKeyword):
		return parsed{left: args[1], negated: true}, nil
	case len(args) == 3 && (args[1] == OpEqual || args[1] == OpNotEqual):
		return parsed{left: args[0], op: args[1], right: args[2]}, nil
	}
	return parsed{}, fmt.Errorf("malformed condition %q (expected one of: %s)", strings.Join(args, " "), Usage)
}

// equal compares the two sides case-insensitively, since the values usually
// come from something a person typed at an install prompt.
func equal(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
