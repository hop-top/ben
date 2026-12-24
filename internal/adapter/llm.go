// Package adapter — LLM adapter: provider-agnostic streaming chat endpoints.
//
// A candidate names its endpoint explicitly (provider, base_url, model,
// api_key_env); the provider decides wire format. Providers implement
// llmProvider, so adding one (gemini, bedrock, ...) is one new file plus an
// entry in llmProviders. Without an endpoint the provider is guessed from the
// model prefix (claude* / gpt*) and the public cloud URLs are used.
//
// No SDKs: the protocols are small, and the metrics need per-chunk timing
// (ttft/ttfa) that SDK stream wrappers hide.
package adapter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"hop.top/ben/internal/spec"
)

const (
	anthropicURL = "https://api.anthropic.com/v1/messages"
	openaiURL    = "https://api.openai.com/v1/chat/completions"

	defaultMaxTokens = 4096
	defaultTimeout   = 120 * time.Second
)

// genParams are the generation parameters of one request. Nil = omit, so the
// server default applies.
type genParams struct {
	MaxTokens   int
	Temperature *float64
	TopP        *float64
}

// llmProvider is one wire protocol.
type llmProvider interface {
	name() string
	// defaultKeyEnv is the env var read when the candidate targets the public
	// cloud URL and names no api_key_env.
	defaultKeyEnv() string
	// url maps a user base_url to the full request URL.
	url(baseURL string) string
	// request builds the streaming POST. key may be empty (no auth header).
	request(ctx context.Context, url, key, model, prompt string, g genParams) (*http.Request, error)
	// stream consumes an SSE body, feeding st.
	stream(r io.Reader, st *streamState) error
	// whole consumes a non-streamed JSON body (servers that ignore stream=true).
	whole(raw []byte, st *streamState) error
	// errMessage extracts a human message from an error body ("" = unknown).
	errMessage(raw []byte) string
}

var llmProviders = map[string]llmProvider{
	"openai":    openAIProvider{},
	"anthropic": anthropicProvider{},
}

func providerNames() string {
	names := make([]string, 0, len(llmProviders))
	for n := range llmProviders {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// LLMAdapter implements Adapter for LLM candidates.
type LLMAdapter struct {
	// AnthropicEndpoint and OpenAIEndpoint are the full cloud request URLs,
	// used when a candidate gives no base_url. Overridable for tests.
	AnthropicEndpoint string
	OpenAIEndpoint    string
	httpClient        *http.Client
}

// NewLLM creates an LLMAdapter with production endpoints. The HTTP client has
// no overall timeout: the per-candidate timeout is a context deadline that
// also covers reading the stream.
func NewLLM() *LLMAdapter {
	return &LLMAdapter{
		AnthropicEndpoint: anthropicURL,
		OpenAIEndpoint:    openaiURL,
		httpClient:        &http.Client{},
	}
}

type llmTarget struct {
	p       llmProvider
	url     string
	model   string
	keyEnv  string // env var to read ("" = send no credentials)
	require bool   // an empty value for keyEnv is an error
}

func (a *LLMAdapter) resolve(c spec.Candidate) (llmTarget, error) {
	model := c.Model
	if model == "" {
		model = c.Name
	}
	ep := c.Endpoint
	if ep == nil {
		// Fallback: guess the provider from the model prefix.
		switch {
		case strings.HasPrefix(model, "claude"):
			ep = &spec.Endpoint{Provider: "anthropic"}
		case strings.HasPrefix(model, "gpt"):
			ep = &spec.Endpoint{Provider: "openai"}
		default:
			return llmTarget{}, fmt.Errorf("llm: candidate %q: no endpoint and model %q has no claude*/gpt* prefix; set endpoint.provider and endpoint.base_url", c.Name, model)
		}
	}
	p, ok := llmProviders[ep.Provider]
	if !ok {
		return llmTarget{}, fmt.Errorf("llm: candidate %q: unknown provider %q (supported: %s)", c.Name, ep.Provider, providerNames())
	}
	if ep.Model != "" {
		model = ep.Model
	}
	t := llmTarget{p: p, model: model}
	switch {
	case ep.BaseURL != "":
		t.url = p.url(ep.BaseURL)
	case ep.Provider == "anthropic":
		t.url = a.AnthropicEndpoint
	default:
		t.url = a.OpenAIEndpoint
	}
	switch {
	case ep.APIKeyEnv != "":
		t.keyEnv, t.require = ep.APIKeyEnv, true
	case ep.BaseURL == "":
		t.keyEnv, t.require = p.defaultKeyEnv(), true
	}
	return t, nil
}

// Run executes the LLM call for candidate c and returns a Result.
func (a *LLMAdapter) Run(ctx context.Context, c spec.Candidate, input map[string]string) (*Result, error) {
	start := time.Now()
	fail := func(err error, model string, st *streamState) (*Result, error) {
		el := time.Since(start)
		r := &Result{ExitCode: 1, Err: err, DurationMs: el.Milliseconds(), Duration: el,
			Metadata: map[string]any{"model": model}}
		if st != nil {
			r.Output = st.answer.String()
		}
		return r, err
	}

	t, err := a.resolve(c)
	if err != nil {
		return fail(err, c.Model, nil)
	}
	var key string
	if t.keyEnv != "" {
		key = os.Getenv(t.keyEnv)
		if key == "" && t.require {
			return fail(fmt.Errorf("llm: %s not set", t.keyEnv), t.model, nil)
		}
	}

	prompt := spec.Template(c.Cmd, input)
	if prompt == "" {
		// No cmd override — use task prompt from input map directly.
		prompt = input["prompt"]
	}
	if strings.TrimSpace(prompt) == "" {
		return fail(fmt.Errorf("llm: candidate %q: empty prompt (set task.prompt, task.input.prompt or cmd)", c.Name), t.model, nil)
	}

	timeout := defaultTimeout
	if c.Timeout != "" {
		if d, err := time.ParseDuration(c.Timeout); err == nil && d > 0 {
			timeout = d
		}
	}
	g := genParams{MaxTokens: defaultMaxTokens, Temperature: c.Temperature, TopP: c.TopP}
	if c.MaxTokens != nil {
		g.MaxTokens = *c.MaxTokens
	}

	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	st := &streamState{}
	start = time.Now()
	st.start = start
	apiErr := a.call(rctx, t, key, prompt, g, st)
	if apiErr != nil && ctx.Err() == nil && errors.Is(rctx.Err(), context.DeadlineExceeded) {
		apiErr = fmt.Errorf("llm: %s: timeout after %s (raise the candidate timeout): %w", t.p.name(), timeout, apiErr)
	}
	if apiErr != nil {
		return fail(apiErr, t.model, st)
	}

	elapsed := time.Since(start)
	return &Result{
		Output:     st.answer.String(),
		ExitCode:   0,
		DurationMs: elapsed.Milliseconds(),
		Duration:   elapsed,
		Metadata:   st.metadata(t.model, elapsed),
	}, nil
}

func (a *LLMAdapter) call(ctx context.Context, t llmTarget, key, prompt string, g genParams, st *streamState) error {
	name := t.p.name()
	req, err := t.p.request(ctx, t.url, key, t.model, prompt, g)
	if err != nil {
		return fmt.Errorf("llm: build request: %w", err)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("llm: %s http: %w", name, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		msg := t.p.errMessage(raw)
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
			if len(msg) > 200 {
				msg = msg[:200]
			}
		}
		if msg == "" {
			return fmt.Errorf("llm: %s API error: status %d", name, resp.StatusCode)
		}
		return fmt.Errorf("llm: %s API error: status %d: %s", name, resp.StatusCode, msg)
	}

	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("llm: read body: %w", err)
		}
		if err := t.p.whole(raw, st); err != nil {
			return err
		}
	} else if err := t.p.stream(resp.Body, st); err != nil {
		return err
	}
	if !st.got {
		return fmt.Errorf("llm: %s: empty response", name)
	}
	return nil
}
