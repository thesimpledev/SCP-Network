package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

const (
	maxRetries            = 2
	maxResponseBytes      = 10 << 20
	maxServerRetryAfter   = time.Minute
	openAIDefaultBaseURL  = "https://api.openai.com/v1"
	defaultInitialBackoff = 500 * time.Millisecond
	defaultMaxBackoff     = 8 * time.Second
)

type tokenUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type completion struct {
	Reply string
	Usage tokenUsage
}

// openAIClient calls the chat completions endpoint, retrying the way the
// official Node SDK does.
type openAIClient struct {
	baseURL      string
	apiKey       func(ctx context.Context) (string, error)
	httpClient   *http.Client
	initialDelay time.Duration
	maxDelay     time.Duration
}

type apiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type completionRequest struct {
	Model           string       `json:"model"`
	Messages        []apiMessage `json:"messages"`
	ReasoningEffort string       `json:"reasoning_effort"`
	Verbosity       string       `json:"verbosity"`
}

type completionResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage tokenUsage `json:"usage"`
}

func buildRequest(conversation []chatMessage) completionRequest {
	messages := make([]apiMessage, 0, len(conversation)+1)
	messages = append(messages, apiMessage{Role: "system", Content: systemPrompt})
	for _, msg := range conversation {
		role := "assistant"
		if msg.Type == "user" {
			role = "user"
		}
		messages = append(messages, apiMessage{Role: role, Content: msg.Message})
	}
	return completionRequest{Model: chatModel, Messages: messages, ReasoningEffort: "low", Verbosity: "low"}
}

func (c *openAIClient) complete(ctx context.Context, conversation []chatMessage) (completion, error) {
	key, err := c.apiKey(ctx)
	if err != nil {
		return completion{}, err
	}
	body, err := json.Marshal(buildRequest(conversation))
	if err != nil {
		return completion{}, fmt.Errorf("encode completion request: %w", err)
	}
	for retries := 0; ; retries++ {
		result, header, retryable, err := c.attempt(ctx, key, body)
		if err == nil {
			return result, nil
		}
		if !retryable || retries == maxRetries {
			return completion{}, err
		}
		delay := retryDelay(header, retries, c.initialDelay, c.maxDelay, 1-rand.Float64()*0.25) // #nosec G404 -- backoff jitter, not security sensitive
		if waitErr := sleepContext(ctx, delay); waitErr != nil {
			return completion{}, errors.Join(err, waitErr)
		}
	}
}

// attempt makes one request. On failure it reports whether a retry may help.
func (c *openAIClient) attempt(ctx context.Context, key string, body []byte) (completion, http.Header, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return completion{}, nil, false, fmt.Errorf("build completion request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return completion{}, nil, ctx.Err() == nil, fmt.Errorf("call OpenAI: %w", err)
	}
	defer func() { _ = response.Body.Close() }() // nothing useful to do if closing a read body fails
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxResponseBytes)) // drain so the connection can be reused; errors do not matter here
		return completion{}, response.Header, retryableStatus(response.StatusCode), fmt.Errorf("OpenAI returned status %d", response.StatusCode)
	}
	result, err := decodeCompletion(response.Body)
	return result, nil, false, err
}

func decodeCompletion(body io.Reader) (completion, error) {
	var parsed completionResponse
	if err := json.NewDecoder(io.LimitReader(body, maxResponseBytes)).Decode(&parsed); err != nil {
		return completion{}, fmt.Errorf("decode OpenAI response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return completion{}, errors.New("OpenAI response has no choices")
	}
	return completion{Reply: parsed.Choices[0].Message.Content, Usage: parsed.Usage}, nil
}

func retryableStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooManyRequests:
		return true
	}
	return status >= http.StatusInternalServerError
}

// retryDelay follows the Node SDK: a server-requested delay under a minute
// wins, otherwise exponential backoff from initial, capped at maxDelay, with jitter.
func retryDelay(header http.Header, retriesDone int, initial, maxDelay time.Duration, jitter float64) time.Duration {
	if requested, ok := serverRetryAfter(header); ok && requested > 0 && requested < maxServerRetryAfter {
		return requested
	}
	backoff := initial << min(retriesDone, 30)
	if backoff <= 0 || backoff > maxDelay {
		backoff = maxDelay
	}
	return time.Duration(float64(backoff) * jitter)
}

func serverRetryAfter(header http.Header) (time.Duration, bool) {
	if ms, err := strconv.ParseFloat(header.Get("Retry-After-Ms"), 64); err == nil {
		return time.Duration(ms * float64(time.Millisecond)), true
	}
	value := header.Get("Retry-After")
	if seconds, err := strconv.ParseFloat(value, 64); err == nil {
		return time.Duration(seconds * float64(time.Second)), true
	}
	if when, err := http.ParseTime(value); err == nil {
		return time.Until(when), true
	}
	return 0, false
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
