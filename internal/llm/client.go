// Package llm provides LLM client functionality for Cozen
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Client is the LLM client that implements core.LLMClient interface
type Client struct {
	endpoints map[string]string
	apiKeys   map[string]string
	httpClient *http.Client
	logger    *logrus.Entry
}

// SendStreamingRequest sends a streaming request to an LLM
func (c *Client) SendStreamingRequest(ctx context.Context, req core.LLMRequest) (<-chan core.LLMResponse, error) {
	// For now, implement as non-streaming and send single response
	// Real streaming would require SSE support
	ch := make(chan core.LLMResponse, 1)
	
	go func() {
		defer close(ch)
		
		resp, err := c.SendRequest(ctx, req)
		if err != nil {
			ch <- core.LLMResponse{
				Provider: req.Provider,
				Error:    err.Error(),
			}
			return
		}
		ch <- *resp
	}()
	
	return ch, nil
}

// NewClient creates a new LLM client
func NewClient(endpoints, apiKeys map[string]string) *Client {
	return &Client{
		endpoints: endpoints,
		apiKeys:   apiKeys,
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
		logger: logrus.WithField("component", "llm_client"),
	}
}

// SendRequest sends a request to an LLM
func (c *Client) SendRequest(ctx context.Context, req core.LLMRequest) (*core.LLMResponse, error) {
	// Get endpoint and API key
	endpoint, ok := c.endpoints[req.Provider]
	if !ok {
		return nil, fmt.Errorf("unknown provider: %s", req.Provider)
	}

	apiKey, _ := c.apiKeys[req.Provider]

	// Create request based on provider
	var httpReq *http.Request
	var err error

	switch req.Provider {
	case "openai":
		httpReq, err = c.createOpenAIRequest(ctx, endpoint, apiKey, req)
	case "anthropic":
		httpReq, err = c.createAnthropicRequest(ctx, endpoint, apiKey, req)
	case "deepseek":
		httpReq, err = c.createDeepSeekRequest(ctx, endpoint, apiKey, req)
	default:
		return nil, fmt.Errorf("unsupported provider: %s", req.Provider)
	}

	if err != nil {
		return nil, err
	}

	// Send request
	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()

	// Parse response
	return c.parseResponse(httpResp, req.Provider)
}

// createOpenAIRequest creates an OpenAI API request
func (c *Client) createOpenAIRequest(ctx context.Context, endpoint, apiKey string, req core.LLMRequest) (*http.Request, error) {
	url := endpoint + "/chat/completions"

	// Convert messages to OpenAI format
	oaiMessages := make([]map[string]string, len(req.Messages))
	for i, msg := range req.Messages {
		oaiMessages[i] = map[string]string{
			"role":    msg.Role,
			"content": msg.Content,
		}
	}

	// If no messages, use prompt as single user message
	if len(oaiMessages) == 0 {
		oaiMessages = []map[string]string{
			{"role": "user", "content": req.Prompt},
		}
	}

	payload := map[string]interface{}{
		"model":       req.Model,
		"messages":    oaiMessages,
		"temperature": req.Temperature,
		"max_tokens":  req.MaxTokens,
		"stream":      req.Stream,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)

	return httpReq, nil
}

// createAnthropicRequest creates an Anthropic API request
func (c *Client) createAnthropicRequest(ctx context.Context, endpoint, apiKey string, req core.LLMRequest) (*http.Request, error) {
	url := endpoint + "/messages"

	// Convert messages to Anthropic format
	anthropicMessages := make([]map[string]interface{}, len(req.Messages))
	for i, msg := range req.Messages {
		anthropicMessages[i] = map[string]interface{}{
			"role": msg.Role,
			"content": msg.Content,
		}
	}

	payload := map[string]interface{}{
		"model":       req.Model,
		"messages":    anthropicMessages,
		"temperature": req.Temperature,
		"max_tokens":  req.MaxTokens,
		"stream":      req.Stream,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	return httpReq, nil
}

// createDeepSeekRequest creates a DeepSeek API request
func (c *Client) createDeepSeekRequest(ctx context.Context, endpoint, apiKey string, req core.LLMRequest) (*http.Request, error) {
	url := endpoint + "/chat/completions"

	// DeepSeek uses OpenAI-compatible API
	return c.createOpenAIRequest(ctx, url, apiKey, req)
}

// parseResponse parses the HTTP response based on provider
func (c *Client) parseResponse(httpResp *http.Response, provider string) (*core.LLMResponse, error) {
	if httpResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("LLM API error: %s", httpResp.Status)
	}

	var response core.LLMResponse
	response.Provider = provider

	var result map[string]interface{}
	if err := json.NewDecoder(httpResp.Body).Decode(&result); err != nil {
		return nil, err
	}

	switch provider {
	case "openai":
		return c.parseOpenAIResponse(result)
	case "anthropic":
		return c.parseAnthropicResponse(result)
	case "deepseek":
		return c.parseDeepSeekResponse(result)
	default:
		return nil, fmt.Errorf("unsupported provider: %s", provider)
	}
}

// parseOpenAIResponse parses OpenAI API response
func (c *Client) parseOpenAIResponse(result map[string]interface{}) (*core.LLMResponse, error) {
	response := &core.LLMResponse{Provider: "openai"}

	if choices, ok := result["choices"].([]interface{}); ok && len(choices) > 0 {
		if choice, ok := choices[0].(map[string]interface{}); ok {
			if msg, ok := choice["message"].(map[string]interface{}); ok {
				if content, ok := msg["content"].(string); ok {
					response.Content = content
				}
				if finishReason, ok := choice["finish_reason"].(string); ok {
					response.FinishReason = finishReason
				}
			}
			if text, ok := choice["text"].(string); ok {
				response.Content = text
			}
		}
	}

	if usage, ok := result["usage"].(map[string]interface{}); ok {
		if promptTokens, ok := usage["prompt_tokens"].(float64); ok {
			response.Usage.PromptTokens = int(promptTokens)
		}
		if completionTokens, ok := usage["completion_tokens"].(float64); ok {
			response.Usage.CompletionTokens = int(completionTokens)
		}
		if totalTokens, ok := usage["total_tokens"].(float64); ok {
			response.Usage.TotalTokens = int(totalTokens)
		}
	}

	if model, ok := result["model"].(string); ok {
		response.Model = model
	}

	if id, ok := result["id"].(string); ok {
		response.RequestID = id
	}

	return response, nil
}

// parseAnthropicResponse parses Anthropic API response
func (c *Client) parseAnthropicResponse(result map[string]interface{}) (*core.LLMResponse, error) {
	response := &core.LLMResponse{Provider: "anthropic"}

	if content, ok := result["content"].([]interface{}); ok && len(content) > 0 {
		if contentBlock, ok := content[0].(map[string]interface{}); ok {
			if text, ok := contentBlock["text"].(string); ok {
				response.Content = text
			}
		}
	}

	if usage, ok := result["usage"].(map[string]interface{}); ok {
		if inputTokens, ok := usage["input_tokens"].(float64); ok {
			response.Usage.PromptTokens = int(inputTokens)
		}
		if outputTokens, ok := usage["output_tokens"].(float64); ok {
			response.Usage.CompletionTokens = int(outputTokens)
		}
	}

	if model, ok := result["model"].(string); ok {
		response.Model = model
	}

	if id, ok := result["id"].(string); ok {
		response.RequestID = id
	}

	response.FinishReason = "end_turn"

	return response, nil
}

// parseDeepSeekResponse parses DeepSeek API response (OpenAI-compatible)
func (c *Client) parseDeepSeekResponse(result map[string]interface{}) (*core.LLMResponse, error) {
	response := &core.LLMResponse{Provider: "deepseek"}

	if choices, ok := result["choices"].([]interface{}); ok && len(choices) > 0 {
		if choice, ok := choices[0].(map[string]interface{}); ok {
			if msg, ok := choice["message"].(map[string]interface{}); ok {
				if content, ok := msg["content"].(string); ok {
					response.Content = content
				}
			}
			if finishReason, ok := choice["finish_reason"].(string); ok {
				response.FinishReason = finishReason
			}
		}
	}

	if usage, ok := result["usage"].(map[string]interface{}); ok {
		if promptTokens, ok := usage["prompt_tokens"].(float64); ok {
			response.Usage.PromptTokens = int(promptTokens)
		}
		if completionTokens, ok := usage["completion_tokens"].(float64); ok {
			response.Usage.CompletionTokens = int(completionTokens)
		}
	}

	if model, ok := result["model"].(string); ok {
		response.Model = model
	}

	return response, nil
}

