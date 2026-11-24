package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// openAIProvider speaks OpenAI Chat Completions: OpenAI itself, Ollama's
// /v1, mlx_lm.server, vLLM, llama.cpp server, colibri, ...
type openAIProvider struct{}

func (openAIProvider) name() string          { return "openai" }
func (openAIProvider) defaultKeyEnv() string { return "OPENAI_API_KEY" }

// url: {base_url}/chat/completions. base_url normally ends in /v1.
func (openAIProvider) url(base string) string {
	return strings.TrimRight(base, "/") + "/chat/completions"
}

type openAIRequest struct {
	Model         string          `json:"model"`
	Messages      []openAIMessage `json:"messages"`
	MaxTokens     int             `json:"max_tokens"`
	Stream        bool            `json:"stream"`
	StreamOptions map[string]any  `json:"stream_options,omitempty"`
	Temperature   *float64        `json:"temperature,omitempty"`
	TopP          *float64        `json:"top_p,omitempty"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (openAIProvider) request(ctx context.Context, url, key, model, prompt string, g genParams) (*http.Request, error) {
	body, err := json.Marshal(openAIRequest{
		Model:         model,
		Messages:      []openAIMessage{{Role: "user", Content: prompt}},
		MaxTokens:     g.MaxTokens,
		Stream:        true,
		StreamOptions: map[string]any{"include_usage": true},
		Temperature:   g.Temperature,
		TopP:          g.TopP,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return req, nil
}

// openAIDelta carries both reasoning spellings: reasoning_content (DeepSeek,
// vLLM, mlx) and reasoning (Ollama, OpenRouter).
type openAIDelta struct {
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content"`
	Reasoning        string `json:"reasoning"`
}

type openAIChunk struct {
	Choices []struct {
		Delta   openAIDelta `json:"delta"`
		Message openAIDelta `json:"message"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *openAIChunk) feed(st *streamState, msg bool) {
	for _, ch := range c.Choices {
		d := ch.Delta
		if msg {
			d = ch.Message
		}
		st.reasoning(d.ReasoningContent)
		st.reasoning(d.Reasoning)
		st.content(d.Content)
	}
	if c.Usage != nil {
		st.usage(c.Usage.PromptTokens, c.Usage.CompletionTokens)
	}
}

func (openAIProvider) stream(r io.Reader, st *streamState) error {
	return readSSE(r, func(_, data string) error {
		if strings.TrimSpace(data) == "[DONE]" {
			return errSSEStop
		}
		var c openAIChunk
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			return fmt.Errorf("llm: openai: decode stream chunk: %w", err)
		}
		if c.Error != nil {
			return fmt.Errorf("llm: openai stream error: %s", c.Error.Message)
		}
		c.feed(st, false)
		return nil
	})
}

func (openAIProvider) whole(raw []byte, st *streamState) error {
	var c openAIChunk
	if err := json.Unmarshal(raw, &c); err != nil {
		return fmt.Errorf("llm: decode openai response: %w", err)
	}
	if c.Error != nil {
		return fmt.Errorf("llm: openai API error: %s", c.Error.Message)
	}
	if len(c.Choices) == 0 {
		return fmt.Errorf("llm: openai: empty choices")
	}
	c.feed(st, true)
	return nil
}

func (openAIProvider) errMessage(raw []byte) string {
	var e openAIChunk
	if json.Unmarshal(raw, &e) == nil && e.Error != nil {
		return e.Error.Message
	}
	return ""
}
