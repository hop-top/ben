package adapter

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"time"
)

// streamState accumulates one streamed completion and its timings.
type streamState struct {
	start time.Time

	answer strings.Builder

	ttft, ttfa    time.Duration
	haveTTFT      bool
	haveTTFA      bool
	deltas        int // non-empty deltas of any kind (token estimate)
	got           bool
	inTok, outTok int
	haveOut       bool
}

// reasoning records a reasoning/thinking delta: counts for ttft, not answer.
func (s *streamState) reasoning(text string) {
	if text == "" {
		return
	}
	s.got = true
	s.deltas++
	if !s.haveTTFT {
		s.ttft, s.haveTTFT = time.Since(s.start), true
	}
}

// content records an answer delta: counts for ttft and ttfa.
func (s *streamState) content(text string) {
	if text == "" {
		return
	}
	s.reasoning(text)
	s.answer.WriteString(text)
	if !s.haveTTFA {
		s.ttfa, s.haveTTFA = time.Since(s.start), true
	}
}

// usage records server-reported token counts (last report wins). Zero counts
// are ignored so a server that reports usage:0 falls back to the estimate.
func (s *streamState) usage(in, out int) {
	if in > 0 {
		s.inTok = in
	}
	if out > 0 {
		s.outTok, s.haveOut = out, true
		s.got = true
	}
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// metadata renders the run's side-channel values. Streaming timings are
// omitted when not measured (non-streamed reply) so their metrics read NaN.
func (s *streamState) metadata(model string, elapsed time.Duration) map[string]any {
	completion := s.outTok
	if !s.haveOut {
		completion = s.deltas
	}
	md := map[string]any{
		"model":                       model,
		"input_tokens":                s.inTok,
		"output_tokens":               completion,
		"completion_tokens":           float64(completion),
		"completion_tokens_estimated": !s.haveOut,
	}
	if s.haveTTFT {
		md["ttft_ms"] = ms(s.ttft)
		if gen := elapsed - s.ttft; gen > 0 && completion > 0 {
			md["tokens_per_s"] = float64(completion) / gen.Seconds()
		}
	}
	if s.haveTTFA {
		md["ttfa_ms"] = ms(s.ttfa)
	}
	return md
}

var errSSEStop = errors.New("sse: stop")

// readSSE parses a Server-Sent Events body, calling fn once per event with
// its name ("" when absent) and joined data. fn returning errSSEStop ends the
// read cleanly; any other error aborts it.
func readSSE(r io.Reader, fn func(event, data string) error) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var event string
	var data []string
	flush := func() error {
		if len(data) == 0 {
			event = ""
			return nil
		}
		err := fn(event, strings.Join(data, "\n"))
		event, data = "", nil
		return err
	}
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				if ferr := flush(); ferr != nil {
					if errors.Is(ferr, errSSEStop) {
						return nil
					}
					return ferr
				}
			case strings.HasPrefix(line, ":"):
			case strings.HasPrefix(line, "event:"):
				event = strings.TrimSpace(line[len("event:"):])
			case strings.HasPrefix(line, "data:"):
				data = append(data, strings.TrimPrefix(line[len("data:"):], " "))
			}
		}
		if err != nil {
			if ferr := flush(); ferr != nil && !errors.Is(ferr, errSSEStop) {
				return ferr
			}
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}
