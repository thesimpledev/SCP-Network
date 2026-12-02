package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type pipelineArg struct {
	Type  string  `json:"type"`
	Value *string `json:"value"`
}

type pipelineBody struct {
	Requests []struct {
		Type string `json:"type"`
		Stmt *struct {
			SQL  string        `json:"sql"`
			Args []pipelineArg `json:"args"`
		} `json:"stmt"`
	} `json:"requests"`
}

func strPtr(s string) *string { return &s }

func sampleEntry() logEntry {
	return logEntry{
		SourceIP:         strPtr("192.0.2.1"),
		UserAgent:        nil,
		Model:            "gpt-5-mini",
		TurnCount:        3,
		UserMessage:      strPtr("what is SCP-173?"),
		Reply:            "It is a statue.",
		ConversationJSON: `[{"type":"user","message":"hi"}]`,
		Usage:            tokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
	}
}

func TestLogSendsInsertThroughPipeline(t *testing.T) {
	var got pipelineBody
	var path, auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
		_, _ = w.Write([]byte(`{"results":[{"type":"ok"},{"type":"ok"}]}`))
	}))
	defer server.Close()

	logger := tursoLogger{url: server.URL, token: "example-token", httpClient: http.DefaultClient}
	if err := logger.insert(context.Background(), sampleEntry()); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if path != "/v2/pipeline" || auth != "Bearer example-token" {
		t.Errorf("path %q, auth %q", path, auth)
	}
	if len(got.Requests) != 2 || got.Requests[0].Type != "execute" || got.Requests[1].Type != "close" {
		t.Fatalf("requests %+v", got.Requests)
	}
	stmt := got.Requests[0].Stmt
	if !strings.Contains(stmt.SQL, "INSERT INTO chat_logs") {
		t.Errorf("sql %q", stmt.SQL)
	}
	want := []pipelineArg{
		{"text", strPtr("192.0.2.1")}, {"null", nil}, {"text", strPtr("gpt-5-mini")},
		{"integer", strPtr("3")}, {"text", strPtr("what is SCP-173?")}, {"text", strPtr("It is a statue.")},
		{"text", strPtr(`[{"type":"user","message":"hi"}]`)},
		{"integer", strPtr("10")}, {"integer", strPtr("5")}, {"integer", strPtr("15")},
	}
	if len(stmt.Args) != len(want) {
		t.Fatalf("%d args, want %d", len(stmt.Args), len(want))
	}
	for i := range want {
		if stmt.Args[i].Type != want[i].Type || !equalPtr(stmt.Args[i].Value, want[i].Value) {
			t.Errorf("arg %d: got %s %v, want %s %v", i, stmt.Args[i].Type, deref(stmt.Args[i].Value), want[i].Type, deref(want[i].Value))
		}
	}
}

func equalPtr(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

func TestInsertReportsStatementErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"results":[{"type":"error","error":{"message":"no such table"}},{"type":"ok"}]}`))
	}))
	defer server.Close()
	logger := tursoLogger{url: server.URL, token: "t", httpClient: http.DefaultClient}
	if err := logger.insert(context.Background(), sampleEntry()); err == nil || !strings.Contains(err.Error(), "no such table") {
		t.Fatalf("got %v", err)
	}
}

func TestInsertReportsHTTPErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	logger := tursoLogger{url: server.URL, token: "t", httpClient: http.DefaultClient}
	if err := logger.insert(context.Background(), sampleEntry()); err == nil {
		t.Fatal("expected an error")
	}
}

func TestLogSkipsWhenNotConfigured(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	for _, logger := range []tursoLogger{
		{url: "", token: "t", httpClient: http.DefaultClient},
		{url: server.URL, token: "", httpClient: http.DefaultClient},
	} {
		logger.log(context.Background(), sampleEntry())
	}
	if calls.Load() != 0 {
		t.Errorf("Turso called %d times", calls.Load())
	}
}

func TestLogSurvivesUnreachableServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()
	logger := tursoLogger{url: url, token: "t", httpClient: http.DefaultClient}
	logger.log(context.Background(), sampleEntry())
}

func TestTursoURLConversion(t *testing.T) {
	cases := map[string]string{
		"libsql://db-example.turso.io":  "https://db-example.turso.io",
		"https://db-example.turso.io":   "https://db-example.turso.io",
		"https://db-example.turso.io/":  "https://db-example.turso.io",
		"http://localhost:8080":         "http://localhost:8080",
		"libsql://db-example.turso.io/": "https://db-example.turso.io",
	}
	for in, want := range cases {
		if got := httpURL(in); got != want {
			t.Errorf("httpURL(%q) = %q, want %q", in, got, want)
		}
	}
}
