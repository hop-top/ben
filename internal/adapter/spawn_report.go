package adapter

import (
	"encoding/json"
	"fmt"
	"io"
)

// SpawnReport is what the re-exec shim writes to its report pipe after
// waiting for the real child: one JSON object, then EOF.
//
// StartError is set when the child could not be started (not found, not
// executable); the other fields are then zero. ExitCode follows
// os.ProcessState.ExitCode: -1 when the child was killed by a signal.
type SpawnReport struct {
	StartError string `json:"start_error,omitempty"`
	ExitCode   int    `json:"exit_code"`
	UserNs     int64  `json:"user_ns"`
	SysNs      int64  `json:"sys_ns"`
	MaxRSSRaw  int64  `json:"max_rss_raw"`
}

// WriteSpawnReport encodes r onto w.
func WriteSpawnReport(w io.Writer, r SpawnReport) error {
	return json.NewEncoder(w).Encode(r)
}

// ReadSpawnReport decodes a report from rd. An empty stream (shim died
// before reporting) is an error.
func ReadSpawnReport(rd io.Reader) (SpawnReport, error) {
	var r SpawnReport
	if err := json.NewDecoder(rd).Decode(&r); err != nil {
		if err == io.EOF {
			return r, fmt.Errorf("spawn report: empty (shim exited without reporting)")
		}
		return r, fmt.Errorf("spawn report: %w", err)
	}
	return r, nil
}

func (r SpawnReport) usage() *procUsage {
	return &procUsage{UserNs: r.UserNs, SysNs: r.SysNs, MaxRSSRaw: r.MaxRSSRaw}
}
