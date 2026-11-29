package adapter

import (
	"os"
	"runtime"
	"time"
)

// MaxRSSToKiB converts a raw ru_maxrss value reported on goos to KiB.
//
// Units per getrusage(2):
//
//	darwin, ios                  bytes
//	linux, android, freebsd,
//	openbsd, netbsd, dragonfly,
//	solaris, illumos, aix        kilobytes (KiB)
//
// A GOOS not listed has no known unit, so the value is reported as
// unavailable (0) instead of guessed. Non-positive input is also 0.
func MaxRSSToKiB(goos string, raw int64) int64 {
	if raw <= 0 {
		return 0
	}
	switch goos {
	case "darwin", "ios":
		return raw / 1024
	case "linux", "android", "freebsd", "openbsd", "netbsd", "dragonfly",
		"solaris", "illumos", "aix":
		return raw
	default:
		return 0
	}
}

// procUsage is a waited child's resource usage. MaxRSSRaw is the kernel's
// ru_maxrss in the platform's native unit (see MaxRSSToKiB); 0 when unknown.
type procUsage struct {
	UserNs    int64
	SysNs     int64
	MaxRSSRaw int64
}

// usageOf extracts usage from a waited process state.
func usageOf(ps *os.ProcessState) *procUsage {
	if ps == nil {
		return nil
	}
	return &procUsage{
		UserNs:    int64(ps.UserTime()),
		SysNs:     int64(ps.SystemTime()),
		MaxRSSRaw: maxRSSRaw(ps),
	}
}

// applyUsage copies child resource usage into r. Fields stay nil when the
// platform cannot report them.
func applyUsage(r *Result, u *procUsage) {
	if u == nil {
		return
	}
	r.CPUUserMs = msPtr(time.Duration(u.UserNs))
	r.CPUSysMs = msPtr(time.Duration(u.SysNs))
	if kib := MaxRSSToKiB(runtime.GOOS, u.MaxRSSRaw); kib > 0 {
		r.MaxRSSKB = &kib
	}
}

func msPtr(d time.Duration) *float64 {
	v := float64(d) / float64(time.Millisecond)
	return &v
}
