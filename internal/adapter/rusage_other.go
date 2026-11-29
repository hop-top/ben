//go:build !unix

package adapter

import "os"

// maxRSSRaw is unavailable on this platform (e.g. windows); the metric is
// omitted rather than reported as 0.
func maxRSSRaw(*os.ProcessState) int64 { return 0 }
