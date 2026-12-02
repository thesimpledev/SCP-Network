package main

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func requestFrom(ip string, headers map[string]string) events.APIGatewayProxyRequest {
	request := events.APIGatewayProxyRequest{Headers: headers}
	request.RequestContext.Identity.SourceIP = ip
	return request
}

func TestReplyReturnsCompletionAndLogsExchange(t *testing.T) {
	var logged []logEntry
	service := chatService{
		complete: func(context.Context, []chatMessage) (completion, error) {
			return completion{Reply: "Statue <b>&</b>.", Usage: tokenUsage{1, 2, 3}}, nil
		},
		log: func(_ context.Context, entry logEntry) { logged = append(logged, entry) },
	}
	conversation := []chatMessage{{"user", "hi"}, {"assistant", "hello"}, {"user", "SCP <173>?"}, {"assistant", "x"}, {"user", "last"}}
	reply, err := service.reply(context.Background(), conversation, requestFrom("192.0.2.1", map[string]string{"User-Agent": "example-agent"}))
	if err != nil || reply != "Statue <b>&</b>." {
		t.Fatalf("got %q, %v", reply, err)
	}
	if len(logged) != 1 {
		t.Fatalf("logged %d entries", len(logged))
	}
	entry := logged[0]
	if deref(entry.SourceIP) != "192.0.2.1" || deref(entry.UserAgent) != "example-agent" {
		t.Errorf("ip %q, agent %q", deref(entry.SourceIP), deref(entry.UserAgent))
	}
	if entry.Model != "gpt-5-mini" || entry.TurnCount != 5 || deref(entry.UserMessage) != "last" || entry.Reply != "Statue <b>&</b>." {
		t.Errorf("entry %+v", entry)
	}
	wantJSON := `[{"type":"user","message":"hi"},{"type":"assistant","message":"hello"},{"type":"user","message":"SCP <173>?"},{"type":"assistant","message":"x"},{"type":"user","message":"last"}]`
	if entry.ConversationJSON != wantJSON {
		t.Errorf("conversation JSON %s", entry.ConversationJSON)
	}
	if entry.Usage != (tokenUsage{1, 2, 3}) {
		t.Errorf("usage %+v", entry.Usage)
	}
}

func TestLogEntryHeaderAndIPFallbacks(t *testing.T) {
	conversation := []chatMessage{{"user", "q"}}
	lower := newLogEntry(requestFrom("", map[string]string{"user-agent": "lower-agent"}), conversation, completion{})
	if deref(lower.UserAgent) != "lower-agent" {
		t.Errorf("lowercase header: %q", deref(lower.UserAgent))
	}
	if lower.SourceIP != nil {
		t.Errorf("empty source IP should be NULL")
	}
	missing := newLogEntry(requestFrom("", nil), conversation, completion{})
	if missing.UserAgent != nil {
		t.Errorf("missing header should be NULL")
	}
}

func TestReplyFailsWithoutLoggingWhenCompletionFails(t *testing.T) {
	logged := 0
	service := chatService{
		complete: func(context.Context, []chatMessage) (completion, error) { return completion{}, errors.New("down") },
		log:      func(context.Context, logEntry) { logged++ },
	}
	if _, err := service.reply(context.Background(), []chatMessage{{"user", "q"}}, requestFrom("", nil)); err == nil {
		t.Fatal("expected an error")
	}
	if logged != 0 {
		t.Errorf("logged a failed exchange")
	}
}
