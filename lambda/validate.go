package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"
)

const (
	maxMessages      = 20
	maxMessageLength = 2000
)

// chatMessage is one turn of the conversation sent by the browser.
type chatMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// validateConversation parses a request body and returns its conversation,
// or a non-empty reason when the body is rejected.
func validateConversation(body string) ([]chatMessage, string) {
	entries, reason := conversationEntries(body)
	if reason != "" {
		return nil, reason
	}
	conversation := make([]chatMessage, 0, len(entries))
	for i, entry := range entries {
		msg, problem := parseMessage(entry, i)
		if problem != "" {
			return nil, problem
		}
		conversation = append(conversation, msg)
	}
	if conversation[len(conversation)-1].Type != "user" {
		return nil, "last message is not from the user"
	}
	return conversation, ""
}

func conversationEntries(body string) ([]json.RawMessage, string) {
	var fields map[string]json.RawMessage
	if err := decodeStrict(body, &fields); err != nil || fields == nil {
		return nil, "body is not an object"
	}
	var entries []json.RawMessage
	raw, ok := fields["conversation"]
	if !ok || json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil, "conversation is not an array"
	}
	if len(entries) == 0 {
		return nil, "conversation is empty"
	}
	if len(entries) > maxMessages {
		return nil, fmt.Sprintf("conversation exceeds %d messages", maxMessages)
	}
	return entries, ""
}

func decodeStrict(body string, target any) error {
	decoder := json.NewDecoder(bytes.NewReader([]byte(body)))
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("unexpected data after JSON value")
	}
	return nil
}

func parseMessage(entry json.RawMessage, index int) (chatMessage, string) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(entry, &fields) != nil || fields == nil {
		return chatMessage{}, fmt.Sprintf("message %d is not an object", index)
	}
	var msg chatMessage
	if json.Unmarshal(fields["type"], &msg.Type) != nil || (msg.Type != "user" && msg.Type != "assistant") {
		return chatMessage{}, fmt.Sprintf("message %d has an unknown type", index)
	}
	if json.Unmarshal(fields["message"], &msg.Message) != nil || msg.Message == "" {
		return chatMessage{}, fmt.Sprintf("message %d is empty or not a string", index)
	}
	if len(utf16.Encode([]rune(msg.Message))) > maxMessageLength {
		return chatMessage{}, fmt.Sprintf("message %d exceeds %d characters", index, maxMessageLength)
	}
	return msg, ""
}
