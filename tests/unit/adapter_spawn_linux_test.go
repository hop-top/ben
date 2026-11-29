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

// On Linux a child's ru_maxrss starts at the spawner's peak unless the spawn
// goes through the shim. Touch 64 MiB here, then measure a tiny child.
func TestCLI_MaxRSSNotInflatedByParent(t *testing.T) {
	parentBallast = make([]byte, 64<<20)
	for i := 0; i < len(parentBallast); i += 4096 {
		parentBallast[i] = 1
	}
	for name, c := range map[string]spec.Candidate{
		"argv":  {Cmd: "true", Args: []string{}},
		"shell": {Cmd: "true"},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := runCLI(t, context.Background(), c)
			require.NoError(t, err)
			require.NotNil(t, r.MaxRSSKB)
			t.Logf("max_rss_kb=%d", *r.MaxRSSKB)
			assert.Greater(t, *r.MaxRSSKB, int64(0))
			assert.Less(t, *r.MaxRSSKB, int64(16<<10), "child peak must not include the parent's 64 MiB")
		})
	}
}
