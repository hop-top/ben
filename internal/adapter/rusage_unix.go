//go:build unix

package adapter

import (
	"os"
	"syscall"
)

// maxRSSRaw returns the raw ru_maxrss of the waited child (native unit), or
// 0 when unavailable.
func maxRSSRaw(ps *os.ProcessState) int64 {
	ru, ok := ps.SysUsage().(*syscall.Rusage)
	if !ok || ru == nil {
		return 0
	}
	return int64(ru.Maxrss)
}
