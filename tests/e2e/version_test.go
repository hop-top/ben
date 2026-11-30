package e2e_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// buildBenLdflags builds ben with extra -ldflags (may be empty).
func buildBenLdflags(t *testing.T, ldflags string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "ben")
	args := []string{"build", "-buildvcs=false"}
	if ldflags != "" {
		args = append(args, "-ldflags", ldflags)
	}
	args = append(args, "-o", bin, "hop.top/ben/cmd/ben")
	cmd := exec.Command("go", args...)
	cmd.Dir = filepath.Join("..", "..")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "go build failed: %s", out)
	return bin
}

// versionsOf returns the bare --version token and result ben_version.
func versionsOf(t *testing.T, ben string) (flag, meta string) {
	t.Helper()
	out, err := exec.Command(ben, "--version").Output()
	require.NoError(t, err)
	fields := strings.Fields(string(out))
	require.NotEmpty(t, fields, "empty --version output")
	flag = strings.TrimPrefix(fields[len(fields)-1], "v")

	cmd := exec.Command(ben, "run",
		"--task", "echo hello",
		"--candidates", "a=cli=echo a",
		"--metric", "latency_ms",
		"--scorer", "single:latency_ms",
		"--format", "json",
	)
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+t.TempDir())
	body, err := cmd.Output()
	require.NoError(t, err, "ben run failed: %s", body)
	var res struct {
		Metadata struct {
			BenVersion string `json:"ben_version"`
		} `json:"metadata"`
	}
	require.NoError(t, json.Unmarshal(body, &res), "not JSON: %s", body)
	return flag, res.Metadata.BenVersion
}

func TestVersion_DefaultBuildAgrees(t *testing.T) {
	flag, meta := versionsOf(t, buildBenLdflags(t, ""))
	assert.Equal(t, meta, flag)
	assert.NotEqual(t, "0.1.0", meta, "hardcoded version leaked")
}

func TestVersion_LdflagsInjected(t *testing.T) {
	ben := buildBenLdflags(t, "-X hop.top/ben/internal/version.Version=1.2.3")
	flag, meta := versionsOf(t, ben)
	assert.Equal(t, "1.2.3", flag)
	assert.Equal(t, "1.2.3", meta)

	out, err := exec.Command(ben, "--version").Output()
	require.NoError(t, err)
	assert.NotContains(t, string(out), "vv", "double v prefix")
}
