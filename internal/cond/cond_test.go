package cond

import "testing"

func TestTruthy(t *testing.T) {
	cases := map[string]bool{
		"":      false,
		" ":     false,
		"0":     false,
		"no":    false,
		"NO":    false,
		"n":     false,
		"false": false,
		"off":   false,
		"yes":   true,
		"YES":   true,
		"1":     true,
		"true":  true,
		"on":    true,
		"8080":  true,
		"maybe": true,
	}
	for in, want := range cases {
		if got := Truthy(in); got != want {
			t.Errorf("Truthy(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestNormalize(t *testing.T) {
	if Normalize("TRUE") != "yes" || Normalize("0") != "no" {
		t.Errorf("Normalize: %q %q", Normalize("TRUE"), Normalize("0"))
	}
}

func TestEval(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"yes"}, true},
		{[]string{"no"}, false},
		{[]string{""}, false},
		{[]string{"NOT", "yes"}, false},
		{[]string{"NOT", "no"}, true},
		{[]string{"not", "no"}, true}, // keyword is case-insensitive
		{[]string{"a", "==", "a"}, true},
		{[]string{"a", "==", "A"}, true}, // values compare case-insensitively
		{[]string{" a ", "==", "a"}, true},
		{[]string{"a", "==", "b"}, false},
		{[]string{"a", "!=", "b"}, true},
		{[]string{"a", "!=", "a"}, false},
		{[]string{"", "==", ""}, true},
	}
	for _, tc := range cases {
		got, err := Eval(tc.args)
		if err != nil {
			t.Errorf("Eval(%q): %v", tc.args, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Eval(%q) = %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestMalformed(t *testing.T) {
	bad := [][]string{
		{},
		{"a", "=="},
		{"a", "=?", "b"},
		{"a", "b"},
		{"a", "==", "b", "c"},
		{"NOT", "a", "==", "b"},
	}
	for _, args := range bad {
		if err := Validate(args); err == nil {
			t.Errorf("Validate(%q) accepted a malformed condition", args)
		}
		if _, err := Eval(args); err == nil {
			t.Errorf("Eval(%q) accepted a malformed condition", args)
		}
	}
}
