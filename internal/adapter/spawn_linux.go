//go:build linux

package adapter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// spawnArg marks a re-exec'd ben as the measurement shim. It is not a cobra
// command, so it never appears in help or the spec manifest.
const spawnArg = "__ben_spawn__"

// On Linux a child's ru_maxrss starts at the spawning process's peak RSS:
// exec folds the old address space's high-water mark into the task, and Go
// spawns with CLONE_VM. Spawning from ben directly would floor every
// measurement at ben's own peak. Spawning from a freshly exec'd shim (small
// address space) and reading the child's rusage there avoids that.

func init() {
	if len(os.Args) >= 3 && os.Args[1] == spawnArg {
		os.Exit(shimMain(os.Args[2], os.Args[3:]))
	}
}

// shimMain runs prog, waits, and writes a SpawnReport to fd 3. It returns
// the shim's own exit status: 0 once a report was written, 125 otherwise.
func shimMain(prog string, args []string) int {
	// Pdeathsig fires when the spawning thread exits; pin it.
	runtime.LockOSThread()
	rep := os.NewFile(3, "report")
	if rep == nil {
		return 125
	}
	defer rep.Close()

	trimShimRSS()

	cmd := exec.Command(prog, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// Own process group so cancellation reaches the child's descendants too
	// (they would otherwise hold the output pipes open). Pdeathsig is the
	// backstop: if the shim is SIGKILLed the child dies with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)

	var r SpawnReport
	if err := cmd.Start(); err != nil {
		r.StartError = err.Error()
	} else {
		done := make(chan struct{})
		go func() {
			select {
			case <-sigs:
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			case <-done:
			}
		}()
		_ = cmd.Wait()
		close(done)
		if u := usageOf(cmd.ProcessState); u != nil {
			r.UserNs, r.SysNs, r.MaxRSSRaw = u.UserNs, u.SysNs, u.MaxRSSRaw
			r.ExitCode = cmd.ProcessState.ExitCode()
		}
	}
	if err := WriteSpawnReport(rep, r); err != nil {
		return 125
	}
	return 0
}

// trimShimRSS lowers the shim's own peak RSS before it spawns the child,
// which inherits it. The shim is a full ben binary; page-in of its code alone
// is several MiB of file-backed RSS. Dropping the executable's text pages
// (they refault from the page cache on demand) and then resetting the
// kernel's peak counter leaves the child's inherited floor near the Go
// runtime's anonymous footprint. Best effort: failures leave the floor
// higher, never wrong.
//
// Only the executable's own r-xp mappings are touched. Text is never written,
// so MADV_DONTNEED cannot lose data there. Read-only data mappings (r--p)
// must be left alone: in a dynamically linked binary (cgo) the RELRO region
// and libc's are r--p but were written by the loader's relocations, and
// discarding them reverts to the unrelocated file contents and crashes.
func trimShimRSS() {
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return
	}
	data, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		// addr-range perms offset dev inode path
		f := strings.Fields(line)
		if len(f) < 6 || f[1] != "r-xp" || f[5] != exe {
			continue
		}
		lo, hi, ok := strings.Cut(f[0], "-")
		if !ok {
			continue
		}
		a, err1 := strconv.ParseUint(lo, 16, 64)
		b, err2 := strconv.ParseUint(hi, 16, 64)
		if err1 != nil || err2 != nil || b <= a {
			continue
		}
		const madvDontneed = 4
		_, _, _ = syscall.Syscall(syscall.SYS_MADVISE, uintptr(a), uintptr(b-a), madvDontneed)
	}
	// "5" resets the peak RSS (VmHWM) to the current RSS.
	_ = os.WriteFile("/proc/self/clear_refs", []byte("5"), 0)
}

func execChild(ctx context.Context, prog string, args []string, env []string, stdin io.Reader, stdout, stderr io.Writer) (childRun, error) {
	exe, err := os.Executable()
	if err != nil {
		return childRun{}, fmt.Errorf("locate ben for spawn shim: %w", err)
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return childRun{}, err
	}
	defer pr.Close()

	cmd := exec.CommandContext(ctx, exe, append([]string{spawnArg, prog}, args...)...)
	// The shim execs the real child with its own environment, so giving the
	// shim exactly the child env delivers it; nil inherits ben's.
	cmd.Env = env
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.ExtraFiles = []*os.File{pw} // fd 3
	// Ask the shim to kill the real child; hard-kill it if it stalls.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second

	// Read the report concurrently so a large report can never block the shim.
	type rd struct {
		r   SpawnReport
		err error
	}
	ch := make(chan rd, 1)
	startErr := cmd.Start()
	_ = pw.Close()
	if startErr != nil {
		return childRun{}, startErr
	}
	go func() {
		r, err := ReadSpawnReport(pr)
		ch <- rd{r, err}
	}()
	waitErr := cmd.Wait()
	got := <-ch

	if ctx.Err() != nil {
		return childRun{}, ctx.Err()
	}
	if waitErr != nil {
		var ee *exec.ExitError
		if !errors.As(waitErr, &ee) || got.err != nil {
			return childRun{}, fmt.Errorf("spawn shim: %w", waitErr)
		}
	}
	if got.err != nil {
		return childRun{}, got.err
	}
	if got.r.StartError != "" {
		return childRun{}, errors.New(got.r.StartError)
	}
	return childRun{ExitCode: got.r.ExitCode, Usage: got.r.usage()}, nil
}
