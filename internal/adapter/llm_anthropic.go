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

const anthropicVersion = "2023-06-01"

// anthropicProvider speaks the Anthropic Messages API.
type anthropicProvider struct{}

func (anthropicProvider) name() string          { return "anthropic" }
func (anthropicProvider) defaultKeyEnv() string { return "ANTHROPIC_API_KEY" }

// url rule: {base_url}/v1/messages, or {base_url}/messages when base_url
// already ends in /v1 (so both https://api.anthropic.com and
// https://proxy/v1 work).
func (anthropicProvider) url(base string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, "/v1") {
		return base + "/messages"
	}
	return base + "/v1/messages"
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	Messages    []anthropicMessage `json:"messages"`
	Stream      bool               `json:"stream"`
	Temperature *float64           `json:"temperature,omitempty"`
	TopP        *float64           `json:"top_p,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (anthropicProvider) request(ctx context.Context, url, key, model, prompt string, g genParams) (*http.Request, error) {
	body, err := json.Marshal(anthropicRequest{
		Model:       model,
		MaxTokens:   g.MaxTokens,
		Messages:    []anthropicMessage{{Role: "user", Content: prompt}},
		Stream:      true,
		Temperature: g.Temperature,
		TopP:        g.TopP,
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
	req.Header.Set("anthropic-version", anthropicVersion)
	if key != "" {
		req.Header.Set("x-api-key", key)
	}
	return req, nil
}

type anthropicUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type anthropicEvent struct {
	Type    string `json:"type"`
	Message struct {
		Usage anthropicUsage `json:"usage"`
	} `json:"message"`
	Delta struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
	} `json:"delta"`
	Usage anthropicUsage `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func (anthropicProvider) stream(r io.Reader, st *streamState) error {
	return readSSE(r, func(_, data string) error {
		var e anthropicEvent
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return fmt.Errorf("llm: anthropic: decode stream event: %w", err)
		}
		switch e.Type {
		case "message_start":
			st.usage(e.Message.Usage.InputTokens, e.Message.Usage.OutputTokens)
		case "content_block_delta":
			switch e.Delta.Type {
			case "text_delta":
				st.content(e.Delta.Text)
			case "thinking_delta":
				st.reasoning(e.Delta.Thinking)
			}
		case "message_delta":
			st.usage(e.Usage.InputTokens, e.Usage.OutputTokens)
		case "message_stop":
			return errSSEStop
		case "error":
			msg := "unknown"
			if e.Error != nil {
				msg = e.Error.Message
			}
			return fmt.Errorf("llm: anthropic stream error: %s", msg)
		}
		return nil
	})
}

type anthropicResponse struct {
	Content []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
	} `json:"content"`
	Usage anthropicUsage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (anthropicProvider) whole(raw []byte, st *streamState) error {
	var ar anthropicResponse
	if err := json.Unmarshal(raw, &ar); err != nil {
		return fmt.Errorf("llm: decode anthropic response: %w", err)
	}
	if ar.Error != nil {
		return fmt.Errorf("llm: anthropic API error: %s", ar.Error.Message)
	}
	if len(ar.Content) == 0 {
		return fmt.Errorf("llm: anthropic: empty content")
	}
	for _, b := range ar.Content {
		switch b.Type {
		case "text":
			st.content(b.Text)
		case "thinking":
			st.reasoning(b.Thinking)
		}
	}
	st.usage(ar.Usage.InputTokens, ar.Usage.OutputTokens)
	return nil
}

func (anthropicProvider) errMessage(raw []byte) string {
	var e anthropicResponse
	if json.Unmarshal(raw, &e) == nil && e.Error != nil {
		return e.Error.Message
	}
	return ""
}
