// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// recorded is a client that answers every request with reply and keeps a line
// for each one, its body included.
func recorded(reply string) (*GraphClient, *[]string) {
	var calls []string
	client := fakeGraph(func(r *http.Request, body string) (int, string) {
		calls = append(calls, strings.TrimSpace(r.Method+" "+strings.TrimPrefix(r.URL.Path, "/v1.0")+" "+body))
		return 200, reply
	})
	return client, &calls
}

func TestParseHold(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"30m": 30 * time.Minute, "1h": time.Hour, "1h30m": 90 * time.Minute, "5m": 5 * time.Minute, "24h": 24 * time.Hour,
	} {
		if got, err := parseHold(in); err != nil || got != want {
			t.Errorf("parseHold(%q) = %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "30", "4m", "25h", "-1h", "soon"} {
		if got, err := parseHold(in); err == nil {
			t.Errorf("parseHold(%q) = %v, want an error", in, got)
		}
	}
}

func TestPresenceHoldsForTheTimeAsked(t *testing.T) {
	cases := []struct {
		args               []string
		preferred, session string
		message            string
	}{
		{[]string{"dnd"}, "PT480M", "PT240M", "Presence set to dnd."},
		{[]string{"dnd", "30m"}, "PT30M", "PT30M", "Presence set to dnd for 30m."},
		{[]string{"busy", "6h"}, "PT360M", "PT240M", "Presence set to busy for 6h."},
	}
	for _, c := range cases {
		client, calls := recorded("{}")
		message, err := setPresence(client, c.args)
		if err != nil || message != c.message {
			t.Errorf("%v: %q, %v", c.args, message, err)
		}
		if len(*calls) != 2 || !strings.Contains((*calls)[0], c.preferred) || !strings.Contains((*calls)[1], c.session) {
			t.Errorf("%v sent %v", c.args, *calls)
		}
	}
	client, calls := recorded("{}")
	for _, args := range [][]string{{"dnd", "soon"}, {"nope"}, {"dnd", "1h", "x"}} {
		if _, err := setPresence(client, args); err == nil {
			t.Errorf("%v was taken", args)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("a bad command sent %v", *calls)
	}
}

func TestStatusMessage(t *testing.T) {
	client, calls := recorded(`{"availability":"Busy","statusMessage":{"message":{"content":"Heads down","contentType":"text"}}}`)
	if got, err := runStatus(client, nil); err != nil || got != "Status message: Heads down" {
		t.Errorf("status: %q, %v", got, err)
	}
	*calls = nil
	if got, err := runStatus(client, []string{"set", `"Back`, `at`, `3"`}); err != nil || got != "Status message set: Back at 3" {
		t.Errorf("set: %q, %v", got, err)
	}
	if got, err := runStatus(client, []string{"clear"}); err != nil || got != "Status message cleared." {
		t.Errorf("clear: %q, %v", got, err)
	}
	want := []string{
		`POST /me/presence/setStatusMessage {"statusMessage":{"message":{"content":"Back at 3","contentType":"text"}}}`,
		`POST /me/presence/setStatusMessage {"statusMessage":{"message":{"content":"","contentType":"text"}}}`,
	}
	if strings.Join(*calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("sent %v", *calls)
	}
	for _, args := range [][]string{{"set"}, {"set", `""`}, {"away"}, {"clear", "now"}} {
		if _, err := runStatus(client, args); err == nil {
			t.Errorf("status %v was taken", args)
		}
	}
	client, _ = recorded(`{"availability":"Busy","statusMessage":null}`)
	if got, err := runStatus(client, nil); err != nil || got != "No status message is set." {
		t.Errorf("none: %q, %v", got, err)
	}
}

func TestOutOfOfficeKeepsTheReplyText(t *testing.T) {
	on := Config{EnableOOO: true}
	client, calls := recorded(`{"status":"disabled","externalAudience":"contactsOnly","internalReplyMessage":"<p>Back Monday</p>","externalReplyMessage":""}`)
	if got, err := runOOO(client, on, nil); err != nil || got != "Automatic replies are off." {
		t.Errorf("ooo: %q, %v", got, err)
	}
	*calls = nil
	got, err := runOOO(client, on, []string{"on"})
	if err != nil || got != "Automatic replies are on: Back Monday" {
		t.Errorf("on: %q, %v", got, err)
	}
	sent := (*calls)[len(*calls)-1]
	for _, part := range []string{"PATCH /me/mailboxSettings", `"status":"alwaysEnabled"`, `"externalAudience":"contactsOnly"`, `Back Monday`, defaultReply} {
		if !strings.Contains(sent, part) {
			t.Errorf("on sent %s, without %s", sent, part)
		}
	}
	*calls = nil
	if got, err := runOOO(client, on, []string{"off"}); err != nil || got != "Automatic replies are off." {
		t.Errorf("off: %q, %v", got, err)
	}
	if want := `PATCH /me/mailboxSettings {"automaticRepliesSetting":{"status":"disabled"}}`; (*calls)[0] != want {
		t.Errorf("off sent %v", *calls)
	}

	*calls = nil
	if _, err := runOOO(client, Config{}, []string{"on"}); err == nil || !strings.Contains(err.Error(), "enable_ooo") {
		t.Errorf("without the opt-in: %v", err)
	}
	if len(*calls) != 0 {
		t.Errorf("without the opt-in it sent %v", *calls)
	}
}

func TestOnlyAnOptInAsksForMorePermissions(t *testing.T) {
	has := func(cfg Config, scope string) bool {
		return strings.Contains(" "+strings.Join(getScopes(cfg), " ")+" ", " "+scope+" ")
	}
	if has(Config{}, "MailboxSettings.ReadWrite") {
		t.Error("asked without an opt-in")
	}
	if !has(Config{EnableOOO: true}, "MailboxSettings.ReadWrite") {
		t.Error("enable_ooo does not ask for its permission")
	}
}

func TestAMissingPermissionSaysHowToGrantIt(t *testing.T) {
	client := fakeGraph(func(*http.Request, string) (int, string) { return 403, "{}" })
	for what, err := range map[string]error{
		"ooo":      second(runOOO(client, Config{EnableOOO: true}, nil)),
		"presence": second(setPresence(client, []string{"dnd"})),
		"status":   second(runStatus(client, []string{"clear"})),
	} {
		if err == nil || !strings.Contains(err.Error(), "blick logout") {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }
