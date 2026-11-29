package unit_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/spec"
)

func runCLI(t *testing.T, ctx context.Context, c spec.Candidate) (*adapter.Result, error) {
	t.Helper()
	c.Name, c.Adapter = "t", "cli"
	return adapter.NewCLI().Run(ctx, c, nil)
}

func skipWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
}

func TestSpawnReport_RoundTrip(t *testing.T) {
	in := adapter.SpawnReport{ExitCode: -1, UserNs: 1500, SysNs: 2500, MaxRSSRaw: 12345}
	var buf bytes.Buffer
	require.NoError(t, adapter.WriteSpawnReport(&buf, in))
	out, err := adapter.ReadSpawnReport(&buf)
	require.NoError(t, err)
	assert.Equal(t, in, out)
}

func TestSpawnReport_StartError(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, adapter.WriteSpawnReport(&buf, adapter.SpawnReport{StartError: "boom"}))
	out, err := adapter.ReadSpawnReport(&buf)
	require.NoError(t, err)
	assert.Equal(t, "boom", out.StartError)
}

func TestSpawnReport_EmptyAndMalformed(t *testing.T) {
	_, err := adapter.ReadSpawnReport(strings.NewReader(""))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty")
	_, err = adapter.ReadSpawnReport(strings.NewReader("{not json"))
	require.Error(t, err)
}

func TestCLI_ExitCodePropagates(t *testing.T) {
	skipWindows(t)
	r, err := runCLI(t, context.Background(), spec.Candidate{Cmd: "exit 7"})
	require.NoError(t, err)
	assert.Equal(t, 7, r.ExitCode)
	r, err = runCLI(t, context.Background(), spec.Candidate{Cmd: "sh", Args: []string{"-c", "exit 3"}})
	require.NoError(t, err)
	assert.Equal(t, 3, r.ExitCode)
}

func TestCLI_SignalTerminatedIsMinusOne(t *testing.T) {
	skipWindows(t)
	r, err := runCLI(t, context.Background(), spec.Candidate{Cmd: "sh", Args: []string{"-c", "kill -9 $$"}})
	require.NoError(t, err)
	assert.Equal(t, -1, r.ExitCode)
}

func TestCLI_StdioPassthrough(t *testing.T) {
	skipWindows(t)
	in := filepath.Join(t.TempDir(), "in.txt")
	require.NoError(t, os.WriteFile(in, []byte("from-stdin"), 0o644))
	r, err := runCLI(t, context.Background(), spec.Candidate{
		Cmd: `cat; echo out; echo err >&2`, InputFile: in})
	require.NoError(t, err)
	assert.Equal(t, "from-stdinout\n\nerr\n", r.Output)
}

func TestCLI_CommandNotFoundIsError(t *testing.T) {
	r, err := runCLI(t, context.Background(), spec.Candidate{Cmd: "/nonexistent/ben-no-such-cmd", Args: []string{}})
	require.Error(t, err)
	assert.NotNil(t, r)
}

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestCLI_CancelKillsRealChild(t *testing.T) {
	skipWindows(t)
	for name, c := range map[string]func(pidf string) spec.Candidate{
		"shell": func(p string) spec.Candidate {
			return spec.Candidate{Cmd: "echo $$ > " + p + "; exec sleep 30"}
		},
		"argv": func(p string) spec.Candidate {
			return spec.Candidate{Cmd: "sh", Args: []string{"-c", "echo $$ > " + p + "; exec sleep 30"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			pidf := filepath.Join(t.TempDir(), "pid")
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := runCLI(t, ctx, c(pidf))
			require.ErrorIs(t, err, context.DeadlineExceeded)
			assert.Less(t, time.Since(start), 8*time.Second)

			b, rerr := os.ReadFile(pidf)
			require.NoError(t, rerr)
			pid, perr := strconv.Atoi(strings.TrimSpace(string(b)))
			require.NoError(t, perr)
			require.Eventually(t, func() bool { return !pidAlive(pid) },
				3*time.Second, 50*time.Millisecond, "real child %d survived cancel", pid)
		})
	}
}
