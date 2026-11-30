package e2e_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun_AlwaysReportsWarmupAndRepeat(t *testing.T) {
	out, se, err := runFilter(t, "--suite", "@suite", "--quiet")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &raw))
	assert.JSONEq(t, `0`, string(raw["warmup"]), "warmup 0 must be present")
	assert.JSONEq(t, `1`, string(raw["repeat"]), "default repeat is 1")

	out, se, err = runFilter(t, "--suite", "@suite", "--quiet", "--repeat", "3", "--warmup", "2")
	require.NoError(t, err, "stdout=%s stderr=%s", out, se)
	require.NoError(t, json.Unmarshal([]byte(out), &raw))
	assert.JSONEq(t, `2`, string(raw["warmup"]))
	assert.JSONEq(t, `3`, string(raw["repeat"]))
}
