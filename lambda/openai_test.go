package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const completionJSON = `{"choices":[{"message":{"role":"assistant","content":"Greetings, O5."}}],
	"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`

func testClient(serverURL string) *openAIClient {
	return &openAIClient{
		baseURL:      serverURL,
		apiKey:       func(context.Context) (string, error) { return "sk-example", nil },
		httpClient:   http.DefaultClient,
		initialDelay: time.Millisecond,
		maxDelay:     5 * time.Millisecond,
	}
}

type sentRequest struct {
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
	Verbosity       string `json:"verbosity"`
	Messages        []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

func TestCompletionRequestShapeAndResult(t *testing.T) {
	var sent sentRequest
	var path, auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(completionJSON))
	}))
	defer server.Close()

	conversation := []chatMessage{{"user", "hello"}, {"assistant", "hi"}, {"user", "SCP-173?"}}
	result, err := testClient(server.URL).complete(context.Background(), conversation)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if path != "/chat/completions" || auth != "Bearer sk-example" {
		t.Errorf("path %q, auth %q", path, auth)
	}
	if sent.Model != "gpt-5-mini" || sent.ReasoningEffort != "low" || sent.Verbosity != "low" {
		t.Errorf("request %+v", sent)
	}
	wantRoles := []string{"system", "user", "assistant", "user"}
	if len(sent.Messages) != len(wantRoles) {
		t.Fatalf("sent %d messages", len(sent.Messages))
	}
	for i, role := range wantRoles {
		if sent.Messages[i].Role != role {
			t.Errorf("message %d role %q, want %q", i, sent.Messages[i].Role, role)
		}
	}
	if sent.Messages[0].Content != systemPrompt || sent.Messages[3].Content != "SCP-173?" {
		t.Errorf("message content not passed through")
	}
	want := completion{Reply: "Greetings, O5.", Usage: tokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}}
	if result != want {
		t.Errorf("result %+v, want %+v", result, want)
	}
}

func failingThenOK(failures int32, status int, header http.Header) (*httptest.Server, *atomic.Int32) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) <= failures {
			for k, v := range header {
				w.Header()[k] = v
			}
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write([]byte(completionJSON))
	}))
	return server, &attempts
}

func TestRetriesRetryableStatuses(t *testing.T) {
	for _, status := range []int{408, 409, 429, 500, 502, 503} {
		server, attempts := failingThenOK(2, status, nil)
		_, err := testClient(server.URL).complete(context.Background(), []chatMessage{{"user", "q"}})
		server.Close()
		if err != nil {
			t.Errorf("status %d: %v", status, err)
		}
		if attempts.Load() != 3 {
			t.Errorf("status %d: %d attempts", status, attempts.Load())
		}
	}
}

func TestGivesUpAfterTwoRetries(t *testing.T) {
	server, attempts := failingThenOK(3, 500, nil)
	defer server.Close()
	if _, err := testClient(server.URL).complete(context.Background(), []chatMessage{{"user", "q"}}); err == nil {
		t.Fatal("expected an error")
	}
	if attempts.Load() != 3 {
		t.Errorf("%d attempts", attempts.Load())
	}
}

func TestDoesNotRetryClientErrors(t *testing.T) {
	for _, status := range []int{400, 401, 404} {
		server, attempts := failingThenOK(1, status, nil)
		_, err := testClient(server.URL).complete(context.Background(), []chatMessage{{"user", "q"}})
		server.Close()
		if err == nil {
			t.Errorf("status %d: expected an error", status)
		}
		if attempts.Load() != 1 {
			t.Errorf("status %d: %d attempts", status, attempts.Load())
		}
	}
}

func TestRetriesConnectionErrors(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) == 1 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		_, _ = w.Write([]byte(completionJSON))
	}))
	defer server.Close()
	if _, err := testClient(server.URL).complete(context.Background(), []chatMessage{{"user", "q"}}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if attempts.Load() != 2 {
		t.Errorf("%d attempts", attempts.Load())
	}
}

func TestMissingKeyFailsWithoutCallingOpenAI(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { attempts.Add(1) }))
	defer server.Close()
	client := testClient(server.URL)
	client.apiKey = func(context.Context) (string, error) { return "", errors.New("no key") }
	if _, err := client.complete(context.Background(), []chatMessage{{"user", "q"}}); err == nil {
		t.Fatal("expected an error")
	}
	if attempts.Load() != 0 {
		t.Errorf("OpenAI called")
	}
}

func TestResponseWithoutChoicesIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[]}`))
	}))
	defer server.Close()
	if _, err := testClient(server.URL).complete(context.Background(), []chatMessage{{"user", "q"}}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestRetryDelayHonorsHeaders(t *testing.T) {
	initial, maxD := 500*time.Millisecond, 8*time.Second
	cases := []struct {
		name   string
		header http.Header
		want   time.Duration
	}{
		{"retry-after-ms", http.Header{"Retry-After-Ms": {"1500"}}, 1500 * time.Millisecond},
		{"retry-after seconds", http.Header{"Retry-After": {"2"}}, 2 * time.Second},
		{"ms wins over seconds", http.Header{"Retry-After-Ms": {"100"}, "Retry-After": {"9"}}, 100 * time.Millisecond},
		{"over a minute ignored", http.Header{"Retry-After": {"120"}}, initial},
		{"unparseable ignored", http.Header{"Retry-After": {"soon"}}, initial},
	}
	for _, c := range cases {
		if got := retryDelay(c.header, 0, initial, maxD, 1); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRetryDelayBacksOffWithJitterAndCap(t *testing.T) {
	initial, maxD := 500*time.Millisecond, 8*time.Second
	if got := retryDelay(nil, 1, initial, maxD, 1); got != time.Second {
		t.Errorf("second retry: %v", got)
	}
	if got := retryDelay(nil, 10, initial, maxD, 1); got != maxD {
		t.Errorf("capped: %v", got)
	}
	if got := retryDelay(nil, 0, initial, maxD, 0.75); got != 375*time.Millisecond {
		t.Errorf("jitter: %v", got)
	}
}

func TestRetryDelayAcceptsHTTPDate(t *testing.T) {
	when := time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat)
	got := retryDelay(http.Header{"Retry-After": {when}}, 0, 500*time.Millisecond, 8*time.Second, 1)
	if got <= time.Second || got > 3*time.Second {
		t.Errorf("got %v", got)
	}
}
