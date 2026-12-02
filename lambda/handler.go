package main

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/aws/aws-lambda-go/events"
)

// modelFunc answers a validated conversation with the assistant's reply text.
type modelFunc func(ctx context.Context, conversation []chatMessage, request events.APIGatewayProxyRequest) (string, error)

type chatHandler struct {
	callModel modelFunc
}

func responseHeaders() map[string]string {
	return map[string]string{
		"Content-Type":                 "application/json",
		"Access-Control-Allow-Origin":  "https://securecontainprotect.network",
		"Access-Control-Allow-Headers": "Content-Type,X-Amz-Date,Authorization,X-Api-Key,X-Amz-Security-Token",
		"Access-Control-Allow-Methods": "POST,GET,OPTIONS",
	}
}

func respond(statusCode int, message string) events.APIGatewayProxyResponse {
	body, err := json.Marshal(map[string]string{"message": message})
	if err != nil {
		panic("marshalling a string map cannot fail: " + err.Error())
	}
	return events.APIGatewayProxyResponse{StatusCode: statusCode, Headers: responseHeaders(), Body: string(body)}
}

// handle never returns an error: every failure becomes an HTTP response.
func (h chatHandler) handle(ctx context.Context, request events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	switch request.HTTPMethod {
	case "OPTIONS":
		return respond(200, "You can use POST, GET or OPTIONS"), nil
	case "POST":
		return h.handlePost(ctx, request), nil
	default:
		return respond(200, "Unsupported Method"), nil
	}
}

func (h chatHandler) handlePost(ctx context.Context, request events.APIGatewayProxyRequest) events.APIGatewayProxyResponse {
	conversation, reason := validateConversation(request.Body)
	if reason != "" {
		slog.Warn("rejected request", "reason", reason)
		return respond(400, "Bad Request")
	}
	reply, err := h.callModel(ctx, conversation, request)
	if err != nil {
		slog.Error("error processing request", "error", err)
		return respond(500, "Internal Server Error")
	}
	return respond(200, reply)
}
