// Package install resolves install-time variables (interactively or from
// flags) and executes an image's install steps on the client machine.
package install

import "regexp"

var varRefRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Substitute replaces ${VAR} references in s with values from vars.
// Unknown references are left untouched.
func Substitute(s string, vars map[string]string) string {
	return varRefRe.ReplaceAllStringFunc(s, func(m string) string {
		if v, ok := vars[m[2:len(m)-1]]; ok {
			return v
		}
		return m
	})
}
