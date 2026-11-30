//go:build linux

package unit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/spec"
)

// On Linux every cli child runs behind the re-exec shim; the env must reach
// the real child, not only the shim, and the shim's own state must not leak.
func TestCandidateEnv_ReachesChildThroughShim(t *testing.T) {
	envBin(t)
	t.Setenv("BEN_T_LEAK", "parent")
	for name, c := range map[string]spec.Candidate{
		"argv":  {Cmd: "env", Args: []string{}},
		"shell": {Cmd: "env"},
	} {
		t.Run(name, func(t *testing.T) {
			c.Env = map[string]string{"BEN_T_SHIM": "ok"}
			r, err := runCLI(t, context.Background(), c)
			require.NoError(t, err)
			assert.Equal(t, "ok", envLines(r.Output)["BEN_T_SHIM"])

			c.ClearEnv = true
			r, err = runCLI(t, context.Background(), c)
			require.NoError(t, err)
			got := envLines(r.Output)
			assert.Equal(t, "ok", got["BEN_T_SHIM"])
			assert.NotContains(t, got, "BEN_T_LEAK")
			assert.NotContains(t, got, "HOME")
		})
	}
}
