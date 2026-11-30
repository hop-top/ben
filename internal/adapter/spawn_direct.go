//go:build !linux

package adapter

import (
	"context"
	"errors"
	"io"
	"os/exec"
)

func execChild(ctx context.Context, prog string, args []string, env []string, stdin io.Reader, stdout, stderr io.Writer) (childRun, error) {
	cmd := exec.CommandContext(ctx, prog, args...)
	cmd.Env = env
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	run := childRun{Usage: usageOf(cmd.ProcessState)}
	if cmd.ProcessState != nil {
		run.ExitCode = cmd.ProcessState.ExitCode()
	}
	if err != nil {
		if ctx.Err() != nil {
			return run, ctx.Err()
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return run, nil
		}
		return run, err
	}
	return run, nil
}
