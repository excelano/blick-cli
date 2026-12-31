// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestTypedTextKeepsItsAngleBracketsAndAmpersands(t *testing.T) {
	const typed = "if x<y & y>z\nthen stop"
	const want = "if x&lt;y &amp; y&gt;z<br>then stop"
	var sent map[string]any
	client := fakeGraph(func(_ *http.Request, body string) (int, string) {
		sent = nil
		_ = json.Unmarshal([]byte(body), &sent)
		return 200, "{}"
	})

	if err := client.SendChatMessage("c1", typed); err != nil {
		t.Fatal(err)
	}
	if got := sent["body"].(map[string]any)["content"]; got != want {
		t.Errorf("chat: got %q, want %q", got, want)
	}
	if err := client.ReplyAllToEmail("m1", typed); err != nil {
		t.Fatal(err)
	}
	if got := sent["comment"]; got != want+"<br><br>" {
		t.Errorf("reply: got %q", got)
	}
	if err := client.ForwardEmail("m1", typed, []string{"a@example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := sent["comment"]; got != want {
		t.Errorf("forward: got %q, want %q", got, want)
	}
}
