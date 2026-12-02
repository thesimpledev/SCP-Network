package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

// chatService gets the model's reply and records the exchange.
type chatService struct {
	complete func(ctx context.Context, conversation []chatMessage) (completion, error)
	log      func(ctx context.Context, entry logEntry)
}

func (s chatService) reply(ctx context.Context, conversation []chatMessage, request events.APIGatewayProxyRequest) (string, error) {
	result, err := s.complete(ctx, conversation)
	if err != nil {
		return "", err
	}
	s.log(ctx, newLogEntry(request, conversation, result))
	return result.Reply, nil
}

func newLogEntry(request events.APIGatewayProxyRequest, conversation []chatMessage, result completion) logEntry {
	return logEntry{
		SourceIP:         nonEmpty(request.RequestContext.Identity.SourceIP),
		UserAgent:        userAgent(request.Headers),
		Model:            chatModel,
		TurnCount:        len(conversation),
		UserMessage:      lastUserMessage(conversation),
		Reply:            result.Reply,
		ConversationJSON: conversationJSON(conversation),
		Usage:            result.Usage,
	}
}

func nonEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func userAgent(headers map[string]string) *string {
	for _, name := range []string{"User-Agent", "user-agent"} {
		if value, ok := headers[name]; ok {
			return &value
		}
	}
	return nil
}

func lastUserMessage(conversation []chatMessage) *string {
	for i := len(conversation) - 1; i >= 0; i-- {
		if conversation[i].Type == "user" {
			return &conversation[i].Message
		}
	}
	return nil
}

// conversationJSON matches JavaScript's JSON.stringify: no HTML escaping.
func conversationJSON(conversation []chatMessage) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(conversation); err != nil {
		panic("encoding validated chat messages cannot fail: " + err.Error())
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
