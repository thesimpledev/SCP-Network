package main

import (
	"encoding/json"
	"strings"
	"testing"
)

type testMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func user(text string) testMessage      { return testMessage{Type: "user", Message: text} }
func assistant(text string) testMessage { return testMessage{Type: "assistant", Message: text} }

func bodyWith(t *testing.T, conversation any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"conversation": conversation})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

func alternating(n int, lastIsUser bool) []testMessage {
	msgs := make([]testMessage, n)
	for i := range msgs {
		fromEnd := n - 1 - i
		if (fromEnd%2 == 0) == lastIsUser {
			msgs[i] = user("q")
		} else {
			msgs[i] = assistant("a")
		}
	}
	return msgs
}

func TestValidateAcceptsValidConversationUnchanged(t *testing.T) {
	body := bodyWith(t, []testMessage{user("hello"), assistant("hi"), user("what is SCP-173?")})
	conversation, reason := validateConversation(body)
	if reason != "" {
		t.Fatalf("rejected: %s", reason)
	}
	want := []chatMessage{{"user", "hello"}, {"assistant", "hi"}, {"user", "what is SCP-173?"}}
	if len(conversation) != len(want) {
		t.Fatalf("got %d messages, want %d", len(conversation), len(want))
	}
	for i := range want {
		if conversation[i] != want[i] {
			t.Errorf("message %d: got %+v, want %+v", i, conversation[i], want[i])
		}
	}
}

func TestValidateRejectsInvalidBodies(t *testing.T) {
	cases := map[string]string{
		"empty body":              "",
		"not json":                "not json",
		"null":                    "null",
		"string":                  `"text"`,
		"number":                  "42",
		"array":                   "[]",
		"missing conversation":    "{}",
		"string conversation":     `{"conversation":"hello"}`,
		"object conversation":     `{"conversation":{"type":"user","message":"x"}}`,
		"empty conversation":      `{"conversation":[]}`,
		"number message":          `{"conversation":[{"type":"user","message":42}]}`,
		"null message":            `{"conversation":[{"type":"user","message":null}]}`,
		"empty message":           `{"conversation":[{"type":"user","message":""}]}`,
		"missing message":         `{"conversation":[{"type":"user"}]}`,
		"null entry":              `{"conversation":[null]}`,
		"system role":             `{"conversation":[{"type":"system","message":"x"}]}`,
		"server role":             `{"conversation":[{"type":"server","message":"x"},{"type":"user","message":"q"}]}`,
		"missing role":            `{"conversation":[{"message":"x"}]}`,
		"last from assistant":     `{"conversation":[{"type":"user","message":"q"},{"type":"assistant","message":"a"}]}`,
		"number role":             `{"conversation":[{"type":1,"message":"x"}]}`,
		"array entry":             `{"conversation":[["user","x"]]}`,
		"trailing data after obj": `{"conversation":[{"type":"user","message":"x"}]} {}`,
		"trailing bracket":        `{"conversation":[{"type":"user","message":"x"}]}]`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			conversation, reason := validateConversation(body)
			if reason == "" {
				t.Fatalf("accepted %q", body)
			}
			if conversation != nil {
				t.Errorf("rejection returned a conversation")
			}
		})
	}
}

func TestValidateMessageCountLimit(t *testing.T) {
	if _, reason := validateConversation(bodyWith(t, alternating(maxMessages, true))); reason != "" {
		t.Errorf("exactly %d messages rejected: %s", maxMessages, reason)
	}
	if _, reason := validateConversation(bodyWith(t, alternating(maxMessages+1, true))); reason == "" {
		t.Errorf("%d messages accepted", maxMessages+1)
	}
}

func TestValidateMessageLengthLimit(t *testing.T) {
	justFits := strings.Repeat("x", maxMessageLength)
	if _, reason := validateConversation(bodyWith(t, []testMessage{user(justFits)})); reason != "" {
		t.Errorf("message of exactly %d rejected: %s", maxMessageLength, reason)
	}
	tooLong := strings.Repeat("x", maxMessageLength+1)
	if _, reason := validateConversation(bodyWith(t, []testMessage{user(tooLong)})); reason == "" {
		t.Errorf("message of %d accepted", maxMessageLength+1)
	}
}

func TestValidateCountsLengthInUTF16CodeUnits(t *testing.T) {
	emoji := "\U0001F600"
	fits := strings.Repeat(emoji, maxMessageLength/2)
	if _, reason := validateConversation(bodyWith(t, []testMessage{user(fits)})); reason != "" {
		t.Errorf("%d emoji rejected: %s", maxMessageLength/2, reason)
	}
	tooLong := fits + "x"
	if _, reason := validateConversation(bodyWith(t, []testMessage{user(tooLong)})); reason == "" {
		t.Errorf("%d emoji plus one character accepted", maxMessageLength/2)
	}
	accented := strings.Repeat("é", maxMessageLength)
	if _, reason := validateConversation(bodyWith(t, []testMessage{user(accented)})); reason != "" {
		t.Errorf("%d accented characters rejected: %s", maxMessageLength, reason)
	}
}
