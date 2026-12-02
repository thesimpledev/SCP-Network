package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

type modelCall struct {
	conversation []chatMessage
	request      events.APIGatewayProxyRequest
}

type stubModel struct {
	calls []modelCall
	reply string
	err   error
}

func (s *stubModel) call(_ context.Context, conversation []chatMessage, request events.APIGatewayProxyRequest) (string, error) {
	s.calls = append(s.calls, modelCall{conversation, request})
	return s.reply, s.err
}

const validBody = `{"conversation":[{"type":"user","message":"hello"}]}`

func handle(t *testing.T, model *stubModel, request events.APIGatewayProxyRequest) events.APIGatewayProxyResponse {
	t.Helper()
	h := chatHandler{callModel: model.call}
	response, err := h.handle(context.Background(), request)
	if err != nil {
		t.Fatalf("handler returned an error: %v", err)
	}
	return response
}

func bodyMessage(t *testing.T, response events.APIGatewayProxyResponse) string {
	t.Helper()
	var body struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(response.Body), &body); err != nil {
		t.Fatalf("body is not JSON: %q", response.Body)
	}
	return body.Message
}

func TestOptionsReturnsCORSHeadersWithoutCallingModel(t *testing.T) {
	model := &stubModel{}
	response := handle(t, model, events.APIGatewayProxyRequest{HTTPMethod: "OPTIONS"})
	if response.StatusCode != 200 {
		t.Errorf("status %d", response.StatusCode)
	}
	if got := response.Headers["Access-Control-Allow-Origin"]; got != "https://securecontainprotect.network" {
		t.Errorf("Allow-Origin %q", got)
	}
	if got := bodyMessage(t, response); got != "You can use POST, GET or OPTIONS" {
		t.Errorf("message %q", got)
	}
	if len(model.calls) != 0 {
		t.Errorf("model called")
	}
}

func TestResponseHeadersDoNotAllowCredentials(t *testing.T) {
	response := handle(t, &stubModel{}, events.APIGatewayProxyRequest{HTTPMethod: "OPTIONS"})
	if _, ok := response.Headers["Access-Control-Allow-Credentials"]; ok {
		t.Errorf("Allow-Credentials header present")
	}
}

func TestValidPostPassesConversationAndRequestToModel(t *testing.T) {
	model := &stubModel{reply: "reply"}
	request := events.APIGatewayProxyRequest{HTTPMethod: "POST", Body: validBody}
	response := handle(t, model, request)
	if response.StatusCode != 200 {
		t.Fatalf("status %d", response.StatusCode)
	}
	if got := bodyMessage(t, response); got != "reply" {
		t.Errorf("message %q", got)
	}
	if response.Headers["Content-Type"] != "application/json" {
		t.Errorf("Content-Type %q", response.Headers["Content-Type"])
	}
	if len(model.calls) != 1 {
		t.Fatalf("model called %d times", len(model.calls))
	}
	call := model.calls[0]
	if len(call.conversation) != 1 || call.conversation[0] != (chatMessage{"user", "hello"}) {
		t.Errorf("conversation %+v", call.conversation)
	}
	if call.request.Body != validBody {
		t.Errorf("request not passed through")
	}
}

func TestInvalidPostsReturnBadRequestWithoutCallingModel(t *testing.T) {
	cases := map[string]string{
		"too many messages": bodyWith(t, alternating(25, true)),
		"not json":          "not json",
		"no body":           "",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			model := &stubModel{}
			response := handle(t, model, events.APIGatewayProxyRequest{HTTPMethod: "POST", Body: body})
			if response.StatusCode != 400 {
				t.Errorf("status %d", response.StatusCode)
			}
			if got := bodyMessage(t, response); got != "Bad Request" {
				t.Errorf("message %q", got)
			}
			if len(model.calls) != 0 {
				t.Errorf("model called")
			}
		})
	}
}

func TestFailingModelReturnsInternalErrorWithoutLeakingIt(t *testing.T) {
	model := &stubModel{err: errors.New("upstream exploded")}
	response := handle(t, model, events.APIGatewayProxyRequest{HTTPMethod: "POST", Body: validBody})
	if response.StatusCode != 500 {
		t.Errorf("status %d", response.StatusCode)
	}
	if got := bodyMessage(t, response); got != "Internal Server Error" {
		t.Errorf("message %q", got)
	}
}

func TestOtherMethodsReturnUnsupportedMethod(t *testing.T) {
	model := &stubModel{}
	response := handle(t, model, events.APIGatewayProxyRequest{HTTPMethod: "GET"})
	if response.StatusCode != 200 {
		t.Errorf("status %d", response.StatusCode)
	}
	if got := bodyMessage(t, response); got != "Unsupported Method" {
		t.Errorf("message %q", got)
	}
	if len(model.calls) != 0 {
		t.Errorf("model called")
	}
}
