//go:build linux

package unit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/spec"
)

var parentBallast []byte

func tinyChildRSS(t *testing.T, c spec.Candidate) int64 {
	t.Helper()
	r, err := runCLI(t, context.Background(), c)
	require.NoError(t, err)
	require.NotNil(t, r.MaxRSSKB)
	require.Greater(t, *r.MaxRSSKB, int64(0))
	return *r.MaxRSSKB
}

// On Linux a child's ru_maxrss starts at the spawner's peak unless the spawn
// goes through the shim. The shim's own startup footprint is a floor that
// depends on build flags (the race detector alone adds ~20 MiB), so assert
// independence from the parent, not an absolute bound: measure a tiny child,
// grow the parent's peak by 64 MiB, measure again; the numbers must match.
func TestCLI_MaxRSSNotInflatedByParent(t *testing.T) {
	for name, c := range map[string]spec.Candidate{
		"argv":  {Cmd: "true", Args: []string{}},
		"shell": {Cmd: "true"},
	} {
		t.Run(name, func(t *testing.T) {
			before := tinyChildRSS(t, c)

			parentBallast = make([]byte, 64<<20)
			for i := 0; i < len(parentBallast); i += 4096 {
				parentBallast[i] = 1
			}
			after := tinyChildRSS(t, c)

			t.Logf("max_rss_kb before=%d after=%d", before, after)
			assert.Less(t, after-before, int64(8<<10),
				"child peak grew with the parent's peak (before=%d after=%d KiB)", before, after)
		})
	}
}
