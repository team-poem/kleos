package cli

import "testing"

// The pull request is a positional argument sitting among flags, one of which
// takes a value. Reading the flag's value as the pull request is the failure
// this pins down.
func TestPositionalArgSkipsFlagsAndTheirValues(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"bare", []string{"159"}, "159"},
		{"after a boolean flag", []string{"--post", "159"}, "159"},
		{"after a flag with a value", []string{"--viewer", "https://kleos.internal", "159"}, "159"},
		{"before a flag with a value", []string{"159", "--viewer", "https://kleos.internal"}, "159"},
		{"flags only", []string{"--post"}, ""},
		{"value flag with nothing after it", []string{"--viewer"}, ""},
		{"nothing", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := positionalArg(tc.args, "--viewer"); got != tc.want {
				t.Errorf("positionalArg(%q) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}
