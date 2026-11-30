package adapter

// childRun is the outcome of a waited child. ExitCode is -1 when the child
// was killed by a signal.
type childRun struct {
	ExitCode int
	Usage    *procUsage
}

// execChild (per-OS, same signature as the doc below) runs prog with args and
// env (nil = inherit ben's; non-nil, even empty, is the child's whole
// environment; prog must already be resolved when env is set), wiring stdin/stdout/stderr, and waits.
// A non-zero exit is not an error. The error is non-nil for context
// cancellation/deadline, start failures, or an unusable measurement path.
// Implementations: spawn_linux.go (re-exec shim, so the parent's peak RSS is
// not inherited by the child) and spawn_direct.go (everything else).
