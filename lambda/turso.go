package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

const insertChatLog = `INSERT INTO chat_logs
                    (source_ip, user_agent, model, turn_count, user_message,
                     ai_response, conversation_json, prompt_tokens, completion_tokens, total_tokens)
                  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// logEntry is one chat exchange as stored in the chat_logs table. Nil
// pointers are stored as NULL.
type logEntry struct {
	SourceIP         *string
	UserAgent        *string
	Model            string
	TurnCount        int
	UserMessage      *string
	Reply            string
	ConversationJSON string
	Usage            tokenUsage
}

// tursoLogger writes chat logs through Turso's HTTP pipeline API.
type tursoLogger struct {
	url        string
	token      string
	httpClient *http.Client
}

type hranaValue struct {
	Type  string  `json:"type"`
	Value *string `json:"value,omitempty"`
}

type hranaRequest struct {
	Type string `json:"type"`
	Stmt *struct {
		SQL  string       `json:"sql"`
		Args []hranaValue `json:"args"`
	} `json:"stmt,omitempty"`
}

type hranaResponse struct {
	Results []struct {
		Type  string `json:"type"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"results"`
}

// log records the exchange. Failures are logged and never returned, so a
// logging problem cannot break the chat reply.
func (l tursoLogger) log(ctx context.Context, entry logEntry) {
	if l.url == "" || l.token == "" {
		slog.Error("Turso logging skipped: TURSO_URL / TURSO_AUTH_TOKEN not set")
		return
	}
	if err := l.insert(ctx, entry); err != nil {
		slog.Error("failed to log chat to Turso", "error", err)
	}
}

func (l tursoLogger) insert(ctx context.Context, entry logEntry) error {
	body, err := json.Marshal(map[string][]hranaRequest{"requests": pipelineRequests(entry)})
	if err != nil {
		return fmt.Errorf("encode pipeline: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, httpURL(l.url)+"/v2/pipeline", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build pipeline request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+l.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := l.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("call Turso: %w", err)
	}
	defer func() { _ = response.Body.Close() }() // nothing useful to do if closing a read body fails
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Turso returned status %d", response.StatusCode)
	}
	return checkResults(response.Body)
}

func pipelineRequests(entry logEntry) []hranaRequest {
	execute := hranaRequest{Type: "execute", Stmt: &struct {
		SQL  string       `json:"sql"`
		Args []hranaValue `json:"args"`
	}{SQL: insertChatLog, Args: []hranaValue{
		optionalText(entry.SourceIP), optionalText(entry.UserAgent), text(entry.Model),
		integer(entry.TurnCount), optionalText(entry.UserMessage), text(entry.Reply),
		text(entry.ConversationJSON), integer(entry.Usage.PromptTokens),
		integer(entry.Usage.CompletionTokens), integer(entry.Usage.TotalTokens),
	}}}
	return []hranaRequest{execute, {Type: "close"}}
}

func checkResults(body io.Reader) error {
	var parsed hranaResponse
	if err := json.NewDecoder(io.LimitReader(body, maxResponseBytes)).Decode(&parsed); err != nil {
		return fmt.Errorf("decode Turso response: %w", err)
	}
	if len(parsed.Results) == 0 {
		return errors.New("Turso response has no results")
	}
	first := parsed.Results[0]
	if first.Type == "ok" {
		return nil
	}
	if first.Error != nil {
		return fmt.Errorf("Turso statement failed: %s", first.Error.Message)
	}
	return fmt.Errorf("Turso statement result %q", first.Type)
}

func text(value string) hranaValue { return hranaValue{Type: "text", Value: &value} }

func optionalText(value *string) hranaValue {
	if value == nil {
		return hranaValue{Type: "null"}
	}
	return text(*value)
}

func integer(value int) hranaValue {
	formatted := strconv.Itoa(value)
	return hranaValue{Type: "integer", Value: &formatted}
}

// httpURL turns a libsql:// database URL into the HTTPS base URL.
func httpURL(databaseURL string) string {
	if rest, ok := strings.CutPrefix(databaseURL, "libsql://"); ok {
		databaseURL = "https://" + rest
	}
	return strings.TrimSuffix(databaseURL, "/")
}
