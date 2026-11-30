package unit_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/spec"
)

// envLines parses `env` output into a map.
func envLines(out string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			m[k] = v
		}
	}
	return m
}

func envBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs env/sh")
	}
	p, err := exec.LookPath("env")
	require.NoError(t, err)
	return p
}

func TestCandidateEnv_OverlayWins(t *testing.T) {
	envBin(t)
	t.Setenv("BEN_T_KEEP", "parent-keep")
	t.Setenv("BEN_T_CLASH", "parent")
	for name, c := range map[string]spec.Candidate{
		"argv":  {Cmd: "env", Args: []string{}},
		"shell": {Cmd: "env"},
	} {
		t.Run(name, func(t *testing.T) {
			c.Env = map[string]string{"BEN_T_CLASH": "candidate", "BEN_T_NEW": "n"}
			r, err := runCLI(t, context.Background(), c)
			require.NoError(t, err)
			got := envLines(r.Output)
			assert.Equal(t, "candidate", got["BEN_T_CLASH"])
			assert.Equal(t, "n", got["BEN_T_NEW"])
			assert.Equal(t, "parent-keep", got["BEN_T_KEEP"], "ben env inherited")
		})
	}
}

func TestCandidateEnv_ClearEnvIsolates(t *testing.T) {
	envBin(t)
	t.Setenv("BEN_T_LEAK", "parent")
	for name, c := range map[string]spec.Candidate{
		"argv":  {Cmd: "env", Args: []string{}},
		"shell": {Cmd: "env"},
	} {
		t.Run(name, func(t *testing.T) {
			c.ClearEnv = true
			c.Env = map[string]string{"BEN_T_ONLY": "1"}
			r, err := runCLI(t, context.Background(), c)
			require.NoError(t, err)
			got := envLines(r.Output)
			assert.Equal(t, "1", got["BEN_T_ONLY"])
			assert.NotContains(t, got, "BEN_T_LEAK")
			assert.NotContains(t, got, "HOME")
			var keys []string
			for k := range got {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			// a shell may add PWD/SHLVL/_/OLDPWD of its own; nothing else.
			for _, k := range keys {
				assert.Contains(t, []string{"BEN_T_ONLY", "PWD", "SHLVL", "_", "OLDPWD"}, k)
			}
		})
	}
}

func TestCandidateEnv_ClearEnvEmptyMapIsEmpty(t *testing.T) {
	envBin(t)
	t.Setenv("BEN_T_LEAK", "parent")
	r, err := runCLI(t, context.Background(),
		spec.Candidate{Cmd: "env", Args: []string{}, ClearEnv: true})
	require.NoError(t, err)
	assert.Equal(t, "", strings.TrimSpace(r.Output))
}

func TestCandidateEnv_ClearEnvDoesNotAffectLookup(t *testing.T) {
	envBin(t)
	// "env" resolves via ben's PATH even though the child has none.
	r, err := runCLI(t, context.Background(), spec.Candidate{
		Cmd: "env", Args: []string{}, ClearEnv: true, Env: map[string]string{"A": "b"}})
	require.NoError(t, err)
	assert.Contains(t, r.Output, "A=b")
}

func TestCandidateEnv_UnresolvableCmdIsClearError(t *testing.T) {
	envBin(t)
	_, err := runCLI(t, context.Background(), spec.Candidate{
		Cmd: "ben-no-such-tool-xyz", Args: []string{}, ClearEnv: true,
		Env: map[string]string{"A": "b"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ben-no-such-tool-xyz")
	assert.Contains(t, err.Error(), "PATH")
}

func TestCandidateEnv_TemplateExpansionInValues(t *testing.T) {
	envBin(t)
	c := spec.Candidate{Name: "t", Adapter: "cli", Cmd: "env", Args: []string{},
		Env: map[string]string{"BEN_T_V": "pre-{{input.x}}-post", "{{input.x}}": "k"}}
	r, err := adapter.NewCLI().Run(context.Background(), c, map[string]string{"x": "val"})
	require.NoError(t, err)
	got := envLines(r.Output)
	assert.Equal(t, "pre-val-post", got["BEN_T_V"])
	assert.Equal(t, "k", got["{{input.x}}"], "keys are not expanded")
}

func TestCandidateEnv_PrepareSeesEnv(t *testing.T) {
	envBin(t)
	f := filepath.Join(t.TempDir(), "p")
	c := spec.Candidate{Name: "t", Adapter: "cli",
		Prepare: `printf %s "$BEN_T_P" > ` + f,
		Cmd:     "true", Env: map[string]string{"BEN_T_P": "{{input.x}}"}}
	_, err := adapter.NewCLI().Run(context.Background(), c, map[string]string{"x": "seen"})
	require.NoError(t, err)
	b, _ := os.ReadFile(f)
	assert.Equal(t, "seen", string(b))

	// clear_env applies to prepare too.
	t.Setenv("BEN_T_LEAK", "parent")
	c.Prepare = `printf %s "${BEN_T_LEAK-unset}" > ` + f
	c.ClearEnv = true
	_, err = adapter.NewCLI().Run(context.Background(), c, nil)
	require.NoError(t, err)
	b, _ = os.ReadFile(f)
	assert.Equal(t, "unset", string(b))
}

func TestSpec_EnvYAMLAndValidation(t *testing.T) {
	dir := t.TempDir()
	load := func(cand string) (*spec.Spec, error) {
		p := filepath.Join(dir, "s.yaml")
		require.NoError(t, os.WriteFile(p, []byte("name: x\ncandidates:\n  - "+cand+"\n"), 0o644))
		return spec.Load(p)
	}
	s, err := load("{name: a, adapter: cli, cmd: c, clear_env: true, env: {A: b, B_2: '{{input.x}}'}}")
	require.NoError(t, err)
	assert.True(t, s.Candidates[0].ClearEnv)
	assert.Equal(t, map[string]string{"A": "b", "B_2": "{{input.x}}"}, s.Candidates[0].Env)

	for name, cand := range map[string]string{
		"empty key": `{name: a, adapter: cli, cmd: c, env: {"": v}}`,
		"equals":    `{name: a, adapter: cli, cmd: c, env: {"A=B": v}}`,
		"nul key":   `{name: a, adapter: cli, cmd: c, env: {"A\0B": v}}`,
		"nul value": `{name: a, adapter: cli, cmd: c, env: {A: "v\0"}}`,
		"eva":       `{name: a, adapter: eva, cmd: c, env: {A: v}}`,
		"llm":       `{name: a, adapter: llm, cmd: c, clear_env: true}`,
	} {
		_, err := load(cand)
		assert.Error(t, err, name)
	}
}

func TestE2E_EnvValuesNotPersisted(t *testing.T) {
	envBin(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, "ben")
	out, err := exec.Command("go", "build", "-buildvcs=false", "-o", bin, "hop.top/ben/cmd/ben").CombinedOutput()
	require.NoError(t, err, "%s", out)
	suite := filepath.Join(dir, "s.yaml")
	require.NoError(t, os.WriteFile(suite, []byte(`name: envsecret
candidates:
  - name: a
    adapter: cli
    cmd: "true"
    env: {API_TOKEN: "s3cr3t-VALUE-{{input.x}}"}
metrics: [latency_ms]
scorer: {strategy: raw}
`), 0o644))
	data := t.TempDir()
	cmd := exec.Command(bin, "run", "--suite", suite, "--input", "x=zz", "--format", "json", "--quiet")
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+data)
	raw, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", raw)
	assert.NotContains(t, string(raw), "s3cr3t")

	files := 0
	require.NoError(t, filepath.WalkDir(data, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		b, _ := os.ReadFile(p)
		assert.NotContains(t, string(b), "s3cr3t", p)
		return nil
	}))
	assert.Greater(t, files, 0, "run result was persisted")
}

func TestCandidateEnv_BinaryPluginSeesEnv(t *testing.T) {
	envBin(t)
	t.Setenv("BEN_T_LEAK", "parent")
	p := filepath.Join(t.TempDir(), "ben-adapter-envp")
	require.NoError(t, os.WriteFile(p, []byte(
		"#!/bin/sh\ncat >/dev/null\nprintf '{\"output\":\"%s|%s\"}' \"$BEN_T_B\" \"${BEN_T_LEAK-unset}\"\n"), 0o755))
	c := spec.Candidate{Name: "t", Adapter: "envp", ClearEnv: true,
		Env: map[string]string{"BEN_T_B": "{{input.x}}"}}
	r, err := adapter.NewBinaryAdapter(p).Run(context.Background(), c, map[string]string{"x": "v"})
	require.NoError(t, err)
	assert.Equal(t, "v|unset", r.Output)
}
