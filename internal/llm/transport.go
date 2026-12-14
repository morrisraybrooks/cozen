package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// poolHTTPClient is shared by every pool request. A self-hosted pod can be
// slow to answer while a model loads, so the timeout is generous.
var poolHTTPClient = &http.Client{Timeout: 180 * time.Second}

// sendToModel performs one request against one endpoint.
func sendToModel(ctx context.Context, m ModelSpec, req core.LLMRequest) (*core.LLMResponse, error) {
	switch m.Kind {
	case KindAnthropic:
		return sendAnthropic(ctx, m, req)
	default:
		return sendOpenAICompatible(ctx, m, req)
	}
}

// messagesFor turns a request into chat messages, falling back to Prompt.
func messagesFor(req core.LLMRequest) []map[string]string {
	if len(req.Messages) > 0 {
		out := make([]map[string]string, 0, len(req.Messages))
		for _, msg := range req.Messages {
			out = append(out, map[string]string{"role": msg.Role, "content": msg.Content})
		}
		return out
	}
	return []map[string]string{{"role": "user", "content": req.Prompt}}
}

// joinURL joins a base URL and a path without doubling the slash.
func joinURL(base, path string) string {
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
}

// readError returns a short, safe description of a failed HTTP response.
// The body is truncated: a pod that returns an HTML error page would
// otherwise fill the log.
func readError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	text := strings.TrimSpace(string(body))
	if text == "" {
		return fmt.Errorf("http %s", resp.Status)
	}
	if len(text) > 300 {
		text = text[:300] + "..."
	}
	return fmt.Errorf("http %s: %s", resp.Status, text)
}

func sendOpenAICompatible(ctx context.Context, m ModelSpec, req core.LLMRequest) (*core.LLMResponse, error) {
	payload := map[string]interface{}{
		"model":    m.Model,
		"messages": messagesFor(req),
	}
	if req.Temperature > 0 {
		payload["temperature"] = req.Temperature
	}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST",
		joinURL(m.BaseURL, "chat/completions"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if key := m.resolveAPIKey(); key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := poolHTTPClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, readError(resp)
	}

	var parsed struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content textContent `json:"content"`
			} `json:"message"`
			Text         string `json:"text"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("could not read reply: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("reply contained no choices")
	}

	content := parsed.Choices[0].Message.Content.String()
	if content == "" {
		content = parsed.Choices[0].Text
	}

	return &core.LLMResponse{
		Model:        valueOr(parsed.Model, m.Model),
		Provider:     m.Name,
		Content:      content,
		FinishReason: parsed.Choices[0].FinishReason,
		RequestID:    parsed.ID,
		Usage: core.LLMUsage{
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
			TotalTokens:      parsed.Usage.TotalTokens,
		},
	}, nil
}

func sendAnthropic(ctx context.Context, m ModelSpec, req core.LLMRequest) (*core.LLMResponse, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		// Anthropic requires max_tokens.
		maxTokens = 4096
	}

	// A system prompt is a top-level field for Anthropic, not a message.
	var system string
	var messages []map[string]string
	for _, msg := range messagesFor(req) {
		if msg["role"] == "system" {
			system = msg["content"]
			continue
		}
		messages = append(messages, msg)
	}

	payload := map[string]interface{}{
		"model":      m.Model,
		"messages":   messages,
		"max_tokens": maxTokens,
	}
	if req.Temperature > 0 {
		payload["temperature"] = req.Temperature
	}
	if system != "" {
		payload["system"] = system
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST",
		joinURL(m.BaseURL, "messages"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	if key := m.resolveAPIKey(); key != "" {
		httpReq.Header.Set("x-api-key", key)
	}

	resp, err := poolHTTPClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, readError(resp)
	}

	var parsed struct {
		ID         string `json:"id"`
		Model      string `json:"model"`
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("could not read reply: %w", err)
	}
	if len(parsed.Content) == 0 {
		return nil, fmt.Errorf("reply contained no content")
	}

	return &core.LLMResponse{
		Model:        valueOr(parsed.Model, m.Model),
		Provider:     m.Name,
		Content:      parsed.Content[0].Text,
		FinishReason: parsed.StopReason,
		RequestID:    parsed.ID,
		Usage: core.LLMUsage{
			PromptTokens:     parsed.Usage.InputTokens,
			CompletionTokens: parsed.Usage.OutputTokens,
			TotalTokens:      parsed.Usage.InputTokens + parsed.Usage.OutputTokens,
		},
	}, nil
}

func valueOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

// Probe checks that an endpoint answers, for the console's Test button.
func Probe(ctx context.Context, m ModelSpec) (*core.LLMResponse, error) {
	return sendToModel(ctx, m, core.LLMRequest{
		Prompt:    "Reply with the single word: ok",
		MaxTokens: 16,
	})
}

// textContent reads an assistant message's content.
//
// The field is a plain string in the original OpenAI format, but several
// compatible providers (Mistral among them) send an array of typed blocks
// instead. Decoding into a string fails outright on those, so accept both
// and join the text blocks.
type textContent struct {
	Text string
}

func (t *textContent) UnmarshalJSON(data []byte) error {
	var asString string
	if err := json.Unmarshal(data, &asString); err == nil {
		t.Text = asString
		return nil
	}

	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &blocks); err != nil {
		// Content can also be null, which is not an error: a reply that
		// only makes a tool call carries no text.
		var null interface{}
		if json.Unmarshal(data, &null) == nil && null == nil {
			return nil
		}
		return err
	}

	var parts []string
	for _, b := range blocks {
		if b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	t.Text = strings.Join(parts, "")
	return nil
}

// String returns the message text.
func (t textContent) String() string { return t.Text }
