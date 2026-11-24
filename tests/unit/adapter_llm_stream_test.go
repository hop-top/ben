package unit_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/metrics"
	"hop.top/ben/internal/spec"
)

// captured holds what a fake server saw on its last request.
type captured struct {
	mu   sync.Mutex
	path string
	hdr  http.Header
	body map[string]any
}

func (c *captured) record(r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var b map[string]any
	_ = json.Unmarshal(raw, &b)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.path, c.hdr, c.body = r.URL.Path, r.Header.Clone(), b
}

// sseServer replays frames as an SSE stream, pausing gap between frames so
// time-to-first-token differs measurably from total latency.
func sseServer(t *testing.T, cap *captured, gap time.Duration, frames ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cap != nil {
			cap.record(r)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for _, f := range frames {
			time.Sleep(gap)
			_, _ = io.WriteString(w, f)
			fl.Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func oaChunk(delta string, extra string) string {
	return fmt.Sprintf("data: {\"choices\":[{\"index\":0,\"delta\":{%s}}]%s}\n\n", delta, extra)
}

const oaDone = "data: [DONE]\n\n"

func oaUsage(in, out int) string {
	return fmt.Sprintf("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d}}\n\n", in, out)
}

func oaCand(base string) spec.Candidate {
	return spec.Candidate{
		Name: "local", Adapter: "llm",
		Endpoint: &spec.Endpoint{Provider: "openai", BaseURL: base + "/v1", Model: "qwen3-8b"},
	}
}

func runLLM(t *testing.T, c spec.Candidate) (*adapter.Result, error) {
	t.Helper()
	return adapter.NewLLM().Run(context.Background(), c, map[string]string{"prompt": "hi"})
}

func metaF(t *testing.T, r *adapter.Result, k string) float64 {
	t.Helper()
	v, ok := r.Metadata[k]
	require.True(t, ok, "metadata %q missing: %v", k, r.Metadata)
	f, ok := v.(float64)
	require.True(t, ok, "metadata %q is %T, want float64", k, v)
	return f
}

// ---- OpenAI-compatible ----

func TestLLMStream_OpenAI_ContentAndUsage(t *testing.T) {
	var cap captured
	srv := sseServer(t, &cap, 15*time.Millisecond,
		oaChunk(`"role":"assistant","content":""`, ""),
		oaChunk(`"content":"Hel"`, ""),
		oaChunk(`"content":"lo"`, ""),
		oaChunk(``, `,"finish_reason":"stop"`),
		oaUsage(7, 2), oaDone)

	r, err := runLLM(t, oaCand(srv.URL))
	require.NoError(t, err)
	assert.Equal(t, 0, r.ExitCode)
	assert.Equal(t, "Hello", r.Output)

	assert.Equal(t, "/v1/chat/completions", cap.path)
	assert.Empty(t, cap.hdr.Get("Authorization"), "no api_key_env on a custom base_url sends no credentials")
	assert.Equal(t, true, cap.body["stream"])
	assert.Equal(t, map[string]any{"include_usage": true}, cap.body["stream_options"])
	assert.Equal(t, "qwen3-8b", cap.body["model"])
	assert.EqualValues(t, 4096, cap.body["max_tokens"])
	assert.NotContains(t, cap.body, "temperature")
	assert.NotContains(t, cap.body, "top_p")

	assert.Equal(t, 2.0, metaF(t, r, "completion_tokens"))
	assert.Equal(t, false, r.Metadata["completion_tokens_estimated"])
	assert.Equal(t, 7, r.Metadata["input_tokens"])
	assert.Equal(t, 2, r.Metadata["output_tokens"])
	assert.Equal(t, "qwen3-8b", r.Metadata["model"])

	ttft, ttfa := metaF(t, r, "ttft_ms"), metaF(t, r, "ttfa_ms")
	lat := float64(r.Duration) / float64(time.Millisecond)
	assert.Greater(t, ttft, 0.0)
	assert.LessOrEqual(t, ttft, ttfa)
	assert.Less(t, ttfa, lat)

	tps := metaF(t, r, "tokens_per_s")
	assert.InDelta(t, 2/((lat-ttft)/1000), tps, tps*0.01)
}

func TestLLMStream_OpenAI_ReasoningFields(t *testing.T) {
	for _, field := range []string{"reasoning_content", "reasoning"} {
		t.Run(field, func(t *testing.T) {
			srv := sseServer(t, nil, 20*time.Millisecond,
				oaChunk(fmt.Sprintf(`%q:"let me think"`, field), ""),
				oaChunk(fmt.Sprintf(`%q:" more"`, field), ""),
				oaChunk(`"content":"42"`, ""),
				oaUsage(3, 9), oaDone)

			r, err := runLLM(t, oaCand(srv.URL))
			require.NoError(t, err)
			assert.Equal(t, "42", r.Output, "reasoning must not leak into the answer")
			assert.Equal(t, 9.0, metaF(t, r, "completion_tokens"))
			// First token is a reasoning one; the answer comes two frames later.
			assert.Less(t, metaF(t, r, "ttft_ms"), metaF(t, r, "ttfa_ms"))
		})
	}
}

func TestLLMStream_OpenAI_NoUsageEstimatesFromDeltas(t *testing.T) {
	srv := sseServer(t, nil, 0,
		oaChunk(`"reasoning_content":"hm"`, ""),
		oaChunk(`"content":"a"`, ""),
		oaChunk(`"content":"b"`, ""),
		oaChunk(`"content":"c"`, ""),
		oaDone)

	r, err := runLLM(t, oaCand(srv.URL))
	require.NoError(t, err)
	assert.Equal(t, "abc", r.Output)
	assert.Equal(t, 4.0, metaF(t, r, "completion_tokens"), "counted deltas incl. reasoning")
	assert.Equal(t, true, r.Metadata["completion_tokens_estimated"])
}

func TestLLMStream_OpenAI_APIKeyEnv(t *testing.T) {
	var cap captured
	srv := sseServer(t, &cap, 0, oaChunk(`"content":"ok"`, ""), oaDone)
	c := oaCand(srv.URL)
	c.Endpoint.APIKeyEnv = "BEN_TEST_KEY"

	t.Setenv("BEN_TEST_KEY", "")
	r, err := runLLM(t, c)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "BEN_TEST_KEY")
	assert.Equal(t, 1, r.ExitCode)

	t.Setenv("BEN_TEST_KEY", "s3cret")
	_, err = runLLM(t, c)
	require.NoError(t, err)
	assert.Equal(t, "Bearer s3cret", cap.hdr.Get("Authorization"))
}

func TestLLMStream_OpenAI_GenerationParams(t *testing.T) {
	var cap captured
	srv := sseServer(t, &cap, 0, oaChunk(`"content":"ok"`, ""), oaDone)
	c := oaCand(srv.URL)
	c.MaxTokens, c.Temperature, c.TopP = intPtr(64), floatPtr(0.25), floatPtr(0.9)

	_, err := runLLM(t, c)
	require.NoError(t, err)
	assert.EqualValues(t, 64, cap.body["max_tokens"])
	assert.InDelta(t, 0.25, cap.body["temperature"], 1e-9)
	assert.InDelta(t, 0.9, cap.body["top_p"], 1e-9)
}

func TestLLMStream_OpenAI_ZeroTemperatureIsSent(t *testing.T) {
	var cap captured
	srv := sseServer(t, &cap, 0, oaChunk(`"content":"ok"`, ""), oaDone)
	c := oaCand(srv.URL)
	c.Temperature = floatPtr(0)
	_, err := runLLM(t, c)
	require.NoError(t, err)
	assert.Contains(t, cap.body, "temperature")
}

func TestLLMStream_OpenAI_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"model not loaded"}}`)
	}))
	defer srv.Close()

	r, err := runLLM(t, oaCand(srv.URL))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "model not loaded")
	assert.Contains(t, err.Error(), "500")
	require.NotNil(t, r)
	assert.Equal(t, 1, r.ExitCode)
}

func TestLLMStream_OpenAI_MidStreamError(t *testing.T) {
	srv := sseServer(t, nil, 0,
		oaChunk(`"content":"par"`, ""),
		"data: {\"error\":{\"message\":\"out of memory\"}}\n\n")

	r, err := runLLM(t, oaCand(srv.URL))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "out of memory")
	assert.Equal(t, "par", r.Output, "partial output is kept")
}

func TestLLMStream_OpenAI_EmptyStreamIsError(t *testing.T) {
	srv := sseServer(t, nil, 0)
	_, err := runLLM(t, oaCand(srv.URL))
	require.Error(t, err)
}

func TestLLMStream_OpenAI_PerCandidateTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Drain the body so the server notices the client hanging up.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()

	c := oaCand(srv.URL)
	c.Timeout = "150ms"
	t0 := time.Now()
	r, err := runLLM(t, c)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timeout")
	assert.Less(t, time.Since(t0), 3*time.Second)
	assert.Equal(t, 1, r.ExitCode)
}

func TestLLMStream_OpenAI_TimeoutCoversWholeStream(t *testing.T) {
	// Headers + first token arrive fast, then the stream stalls.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, oaChunk(`"content":"x"`, ""))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()

	c := oaCand(srv.URL)
	c.Timeout = "150ms"
	r, err := runLLM(t, c)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timeout")
	assert.Equal(t, "x", r.Output)
}

func TestLLMStream_OpenAI_NonStreamingFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"42","reasoning_content":"think"}}],"usage":{"prompt_tokens":3,"completion_tokens":5}}`)
	}))
	defer srv.Close()

	r, err := runLLM(t, oaCand(srv.URL))
	require.NoError(t, err)
	assert.Equal(t, "42", r.Output)
	assert.Equal(t, 5.0, metaF(t, r, "completion_tokens"))
}

// ---- Anthropic ----

func anFrame(typ, data string) string {
	return fmt.Sprintf("event: %s\ndata: %s\n\n", typ, data)
}

func anCand(base string) spec.Candidate {
	return spec.Candidate{
		Name: "cloud", Adapter: "llm",
		Endpoint: &spec.Endpoint{Provider: "anthropic", BaseURL: base, Model: "claude-x", APIKeyEnv: "BEN_TEST_ANTHROPIC"},
	}
}

func anTextStream(gap time.Duration, cap *captured, t *testing.T) *httptest.Server {
	return sseServer(t, cap, gap,
		anFrame("message_start", `{"type":"message_start","message":{"usage":{"input_tokens":11,"output_tokens":1}}}`),
		anFrame("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
		anFrame("ping", `{"type":"ping"}`),
		anFrame("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Par"}}`),
		anFrame("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"is"}}`),
		anFrame("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":6}}`),
		anFrame("message_stop", `{"type":"message_stop"}`))
}

func TestLLMStream_Anthropic_TextAndUsage(t *testing.T) {
	t.Setenv("BEN_TEST_ANTHROPIC", "ak")
	var cap captured
	srv := anTextStream(10*time.Millisecond, &cap, t)

	r, err := runLLM(t, anCand(srv.URL))
	require.NoError(t, err)
	assert.Equal(t, "Paris", r.Output)

	assert.Equal(t, "/v1/messages", cap.path, "base_url without /v1 gets /v1/messages")
	assert.Equal(t, "ak", cap.hdr.Get("x-api-key"))
	assert.NotEmpty(t, cap.hdr.Get("anthropic-version"))
	assert.Equal(t, true, cap.body["stream"])
	assert.Equal(t, "claude-x", cap.body["model"])
	assert.EqualValues(t, 4096, cap.body["max_tokens"])

	assert.Equal(t, 6.0, metaF(t, r, "completion_tokens"), "last output_tokens wins")
	assert.Equal(t, false, r.Metadata["completion_tokens_estimated"])
	assert.Equal(t, 11, r.Metadata["input_tokens"])
	assert.LessOrEqual(t, metaF(t, r, "ttft_ms"), metaF(t, r, "ttfa_ms"))
	assert.Greater(t, metaF(t, r, "tokens_per_s"), 0.0)
}

func TestLLMStream_Anthropic_BaseURLEndingInV1(t *testing.T) {
	t.Setenv("BEN_TEST_ANTHROPIC", "ak")
	var cap captured
	srv := anTextStream(0, &cap, t)

	_, err := runLLM(t, anCand(srv.URL+"/v1/"))
	require.NoError(t, err)
	assert.Equal(t, "/v1/messages", cap.path)
}

func TestLLMStream_Anthropic_ThinkingCountsAsReasoning(t *testing.T) {
	t.Setenv("BEN_TEST_ANTHROPIC", "ak")
	srv := sseServer(t, nil, 20*time.Millisecond,
		anFrame("message_start", `{"type":"message_start","message":{"usage":{"input_tokens":4}}}`),
		anFrame("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}}`),
		anFrame("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"zz"}}`),
		anFrame("content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"yes"}}`),
		anFrame("message_delta", `{"type":"message_delta","usage":{"output_tokens":12}}`),
		anFrame("message_stop", `{"type":"message_stop"}`))

	r, err := runLLM(t, anCand(srv.URL))
	require.NoError(t, err)
	assert.Equal(t, "yes", r.Output)
	assert.Less(t, metaF(t, r, "ttft_ms"), metaF(t, r, "ttfa_ms"))
}

func TestLLMStream_Anthropic_NoUsageEstimates(t *testing.T) {
	t.Setenv("BEN_TEST_ANTHROPIC", "ak")
	srv := sseServer(t, nil, 0,
		anFrame("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"a"}}`),
		anFrame("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"b"}}`),
		anFrame("message_stop", `{"type":"message_stop"}`))

	r, err := runLLM(t, anCand(srv.URL))
	require.NoError(t, err)
	assert.Equal(t, "ab", r.Output)
	assert.Equal(t, 2.0, metaF(t, r, "completion_tokens"))
	assert.Equal(t, true, r.Metadata["completion_tokens_estimated"])
}

func TestLLMStream_Anthropic_Errors(t *testing.T) {
	t.Setenv("BEN_TEST_ANTHROPIC", "ak")

	t.Run("http", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
		}))
		defer srv.Close()
		r, err := runLLM(t, anCand(srv.URL))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid x-api-key")
		assert.Equal(t, 1, r.ExitCode)
	})

	t.Run("mid-stream", func(t *testing.T) {
		srv := sseServer(t, nil, 0,
			anFrame("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"a"}}`),
			anFrame("error", `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`))
		_, err := runLLM(t, anCand(srv.URL))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Overloaded")
	})

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}))
		defer srv.Close()
		c := anCand(srv.URL)
		c.Timeout = "100ms"
		_, err := runLLM(t, c)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "timeout")
	})
}

// ---- Routing / resolution ----

func TestLLMRouting_LegacyPrefixStillStreams(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "k")
	var cap captured
	srv := anTextStream(0, &cap, t)
	a := adapter.NewLLM()
	a.AnthropicEndpoint = srv.URL // legacy full-URL override
	r, err := a.Run(context.Background(),
		spec.Candidate{Name: "c", Adapter: "llm", Model: "claude-sonnet-4-6"}, map[string]string{"prompt": "hi"})
	require.NoError(t, err)
	assert.Equal(t, "Paris", r.Output)
	assert.Equal(t, "k", cap.hdr.Get("x-api-key"))
}

func TestLLMRouting_NoEndpointUnknownPrefixIsError(t *testing.T) {
	r, err := runLLM(t, spec.Candidate{Name: "qwen3", Adapter: "llm", Model: "qwen3"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "endpoint")
	assert.Equal(t, 1, r.ExitCode)
}

func TestLLMRouting_UnknownProvider(t *testing.T) {
	_, err := runLLM(t, spec.Candidate{Name: "x", Adapter: "llm",
		Endpoint: &spec.Endpoint{Provider: "bedrock", BaseURL: "http://127.0.0.1:1"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bedrock")
	assert.Contains(t, err.Error(), "openai")
	assert.Contains(t, err.Error(), "anthropic")
}

func TestLLMRouting_ModelFallbacks(t *testing.T) {
	var cap captured
	srv := sseServer(t, &cap, 0, oaChunk(`"content":"ok"`, ""), oaDone)

	c := spec.Candidate{Name: "by-name", Adapter: "llm", Endpoint: &spec.Endpoint{Provider: "openai", BaseURL: srv.URL + "/v1"}}
	_, err := runLLM(t, c)
	require.NoError(t, err)
	assert.Equal(t, "by-name", cap.body["model"])

	c.Model = "by-model"
	_, err = runLLM(t, c)
	require.NoError(t, err)
	assert.Equal(t, "by-model", cap.body["model"])

	c.Endpoint.Model = "by-endpoint"
	_, err = runLLM(t, c)
	require.NoError(t, err)
	assert.Equal(t, "by-endpoint", cap.body["model"])
}

func TestLLMRouting_ExplicitProviderBeatsPrefix(t *testing.T) {
	// A gpt-named model served by a local OpenAI-compat server and a
	// claude-named model behind an openai proxy: provider wins, not prefix.
	var cap captured
	srv := sseServer(t, &cap, 0, oaChunk(`"content":"ok"`, ""), oaDone)
	c := spec.Candidate{Name: "n", Adapter: "llm", Model: "claude-via-proxy",
		Endpoint: &spec.Endpoint{Provider: "openai", BaseURL: srv.URL + "/v1"}}
	_, err := runLLM(t, c)
	require.NoError(t, err)
	assert.Equal(t, "/v1/chat/completions", cap.path)
}

func TestLLMRouting_CloudDefaultKeyEnv(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	_, err := runLLM(t, spec.Candidate{Name: "g", Adapter: "llm", Model: "gpt-4o",
		Endpoint: &spec.Endpoint{Provider: "openai"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "OPENAI_API_KEY")
}

// ---- Metrics ----

func TestLLMMetrics_ReadStreamingMetadata(t *testing.T) {
	r := &adapter.Result{Metadata: map[string]any{
		"ttft_ms": 12.5, "ttfa_ms": 40.0, "completion_tokens": 30.0, "tokens_per_s": 55.0,
	}}
	for name, want := range map[string]float64{
		"ttft_ms": 12.5, "ttfa_ms": 40, "completion_tokens": 30, "tokens_per_s": 55,
	} {
		m, ok := metrics.Get(name)
		require.True(t, ok, name)
		assert.Equal(t, want, m.Collect(r), name)
	}
	assert.Equal(t, metrics.LowerIsBetter, metrics.DirectionOf("ttft_ms"))
	assert.Equal(t, metrics.LowerIsBetter, metrics.DirectionOf("ttfa_ms"))
	assert.Equal(t, metrics.HigherIsBetter, metrics.DirectionOf("tokens_per_s"))
}

func TestLLMMetrics_AbsentIsNaN(t *testing.T) {
	m, _ := metrics.Get("ttft_ms")
	v := m.Collect(&adapter.Result{})
	assert.True(t, v != v, "unmeasured must be NaN so it is omitted, not 0")
}

func TestLLMMetrics_LatencyKeepsWorking(t *testing.T) {
	srv := sseServer(t, nil, 5*time.Millisecond, oaChunk(`"content":"ok"`, ""), oaDone)
	r, err := runLLM(t, oaCand(srv.URL))
	require.NoError(t, err)
	m, _ := metrics.Get("latency_ms")
	assert.Greater(t, m.Collect(r), 0.0)
	tok, _ := metrics.Get("tokens")
	assert.Greater(t, tok.Collect(r), -1.0)
	assert.True(t, strings.Contains(r.Output, "ok"))
}
