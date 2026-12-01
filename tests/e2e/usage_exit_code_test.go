package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Usage errors (bad flag, bad flag value, wrong positional arity, unknown
// subcommand) exit 2; runtime errors keep their own codes.
func TestUsageErrorsExit2(t *testing.T) {
	ben := sharedBen(t)
	data := t.TempDir()
	cases := []struct {
		name string
		args []string
	}{
		{"unknown flag root", []string{"--bogus"}},
		{"unknown flag subcommand", []string{"list", "--bogus"}},
		{"invalid flag value", []string{"run", "--repeat", "abc"}},
		{"missing positional", []string{"show"}},
		{"extra positional", []string{"show", "a", "b"}},
		{"custom Args validator", []string{"compare", "only-one"}},
		{"extra positional leaf run", []string{"run", "extra"}},
		{"extra positional leaf list", []string{"list", "extra"}},
		{"extra positional nested leaf", []string{"suite", "list", "extra"}},
		{"extra positional kit leaf", []string{"version", "extra"}},
		{"unknown subcommand root", []string{"bogus"}},
		{"unknown subcommand nested", []string{"suite", "bogus"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runBen(t, ben, data, tc.args...)
			assert.Equal(t, 2, r.code, r.all())
		})
	}
}

func TestRuntimeErrorsKeepExitCodes(t *testing.T) {
	ben := sharedBen(t)
	data := t.TempDir()
	r := runBen(t, ben, data, "show", "nonexistent")
	assert.Equal(t, 3, r.code, r.all())
	r = runBen(t, ben, data, "list")
	assert.Equal(t, 0, r.code, r.all())
	r = runBen(t, ben, data, "run", "--task", "x", "--candidates", "a=cli=false", "--metric", "latency_ms", "--format", "json", "--suite", "/nonexistent/suite.yaml")
	assert.Equal(t, 1, r.code, r.all())
}
