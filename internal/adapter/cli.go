package adapter

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"hop.top/ben/internal/spec"
)

// CLI implements Adapter by running a shell command defined in the candidate.
type CLI struct{}

// NewCLI returns a new CLI adapter.
func NewCLI() *CLI { return &CLI{} }

// Run expands {{input.*}} in candidate.Cmd, executes it via sh -c, captures
// combined stdout+stderr, exit code, and wall-clock duration.
//
// When candidate.Args is set (argv form) the program in Cmd is executed
// directly with those arguments and no shell is involved; each arg is
// template-expanded but never word-split.
//
// When candidate.Env or ClearEnv is set, the child (and prepare) get that
// environment (see spec.Candidate.ChildEnv); the command itself is still
// looked up on ben's own PATH.
//
// If candidate.Prepare is set it runs first (untimed, via sh -c) and a failure
// is returned as an error. If candidate.InputFile is set its contents are the
// command's stdin.
//
// CPU time and peak RSS come from the child's rusage after wait. Through a
// shell they cover the shell plus any descendants it waited for; in argv
// form they cover only the target (and its waited descendants). Descendants
// that are not waited (daemonised or background processes) are not counted.
// A non-zero exit code is NOT returned as an error — it goes into Result.ExitCode.
func (a *CLI) Run(ctx context.Context, c spec.Candidate, input map[string]string) (*Result, error) {
	expanded := spec.Template(c.Cmd, input)
	env := c.ChildEnv(os.Environ(), input) // nil unless env/clear_env set

	// Untimed prepare step, before every run.
	if c.Prepare != "" {
		prep := exec.CommandContext(ctx, "sh", "-c", spec.Template(c.Prepare, input))
		prep.Env = env
		if out, err := prep.CombinedOutput(); err != nil {
			if ctx.Err() != nil {
				return &Result{}, ctx.Err()
			}
			return &Result{}, fmt.Errorf("prepare for %q failed: %w: %s", c.Name, err, strings.TrimSpace(string(out)))
		}
	}

	var stdout, stderr bytes.Buffer
	prog, argv := "sh", []string{"-c", expanded}
	if c.Args != nil {
		prog, argv = expanded, make([]string, len(c.Args))
		for i, a := range c.Args {
			argv[i] = spec.Template(a, input)
		}
	}
	if env != nil {
		// Lookup always uses ben's PATH, never the candidate's env, so
		// direct and shim spawns resolve identically.
		path, err := exec.LookPath(prog)
		if err != nil {
			return &Result{}, fmt.Errorf("candidate %q: cannot resolve %q on ben's PATH (env/clear_env do not affect command lookup; use an absolute path): %w", c.Name, prog, err)
		}
		prog = path
	}
	var stdin io.Reader
	if c.InputFile != "" {
		f, err := os.Open(spec.Template(c.InputFile, input))
		if err != nil {
			return &Result{}, fmt.Errorf("input_file for %q: %w", c.Name, err)
		}
		defer func() { _ = f.Close() }()
		stdin = f
	}

	start := time.Now()
	run, runErr := execChild(ctx, prog, argv, env, stdin, &stdout, &stderr)
	elapsed := time.Since(start)

	result := &Result{
		DurationMs: elapsed.Milliseconds(),
		Duration:   elapsed,
	}
	applyUsage(result, run.Usage)

	// Combine stdout + stderr as output, stdout first.
	var out strings.Builder
	out.Write(stdout.Bytes())
	if stderr.Len() > 0 {
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.Write(stderr.Bytes())
	}
	result.Output = out.String()

	if runErr != nil {
		// Context cancellation/deadline is an infrastructure error, as are
		// command-not-found and other start failures.
		return result, runErr
	}
	result.ExitCode = run.ExitCode
	return result, nil
}
