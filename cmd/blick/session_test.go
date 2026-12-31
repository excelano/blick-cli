// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// mailbox answers Graph's mail and chat writes. Each write is logged as
// "id change", a write inside a batch like any other, and refuse names the ids
// whose writes fail.
type mailbox struct {
	log     []string
	batches int
	refuse  map[string]int
}

func (m *mailbox) write(method, path string, body []byte) (int, string) {
	parts := strings.Split(path, "/")
	id := parts[len(parts)-1]
	change := string(body)
	if method == "POST" {
		id, change = parts[len(parts)-2], parts[len(parts)-1]
	}
	if status := m.refuse[id]; status != 0 {
		return status, `{"error":{"message":"refused"}}`
	}
	switch change {
	case `{"isRead":true}`:
		change = "read"
	case `{"isRead":false}`:
		change = "unread"
	case `{"flag":{"flagStatus":"flagged"}}`:
		change = "flagged"
	case `{"flag":{"flagStatus":"notFlagged"}}`:
		change = "unflagged"
	case "move":
		var to struct{ DestinationID string }
		_ = json.Unmarshal(body, &to)
		m.log = append(m.log, id+" to "+to.DestinationID)
		return 201, fmt.Sprintf(`{"id":"%s+","parentFolderId":%q}`, id, to.DestinationID)
	}
	m.log = append(m.log, id+" "+change)
	return 200, "{}"
}

func (m *mailbox) client(read func(r *http.Request) string) *GraphClient {
	client := fakeGraph(func(r *http.Request, body string) (int, string) {
		path := strings.TrimPrefix(r.URL.Path, "/v1.0")
		switch {
		case path == "/$batch":
			m.batches++
			var batch struct {
				Requests []struct {
					ID, Method, URL string
					Body            json.RawMessage
				}
			}
			_ = json.Unmarshal([]byte(body), &batch)
			var answers []string
			for _, r := range batch.Requests {
				status, _ := m.write(r.Method, r.URL, r.Body)
				answers = append(answers, fmt.Sprintf(`{"id":%q,"status":%d,"body":{"error":{"message":"refused"}}}`, r.ID, status))
			}
			slices.Reverse(answers)
			return 200, `{"responses":[` + strings.Join(answers, ",") + `]}`
		case r.Method == "GET":
			return 200, read(r)
		}
		return m.write(r.Method, path, []byte(body))
	})
	client.userMail = "me@contoso.com"
	client.junkFolder = "JUNK"
	return client
}

func sampleItems() []Item {
	return []Item{
		{Kind: "chat", Chat: &ChatMessage{ChatID: "c1", Topic: "Sam", WebURL: "https://teams.example/c1"}},
		{Kind: "email", Email: &Email{ID: "m2", From: "Alex", FromAddress: "alex@contoso.com", Subject: "Deck", Classification: "focused", FolderID: "INBOX"}},
		{Kind: "email", Email: &Email{ID: "m3", From: "Alex", FromAddress: "ALEX@contoso.com", Subject: "RE: Deck", Classification: "focused", FolderID: "INBOX"}},
		{Kind: "email", Email: &Email{ID: "m4", From: "News", FromAddress: "news@example.com", Subject: "Digest", Classification: "other", MailingList: true, FolderID: "INBOX"}},
		{Kind: "email", Email: &Email{ID: "m5", From: "Jo", FromAddress: "jo@contoso.com", Subject: "Accepted: Standup", Classification: "focused", MeetingType: "meetingAccepted", FolderID: "INBOX"}},
		{Kind: "email", Email: &Email{ID: "m6", From: "Alex", FromAddress: "alex@contoso.com", Subject: "Old", IsRead: true, Flagged: true, FolderID: "INBOX"}},
	}
}

func sessionOf(m *mailbox) *session {
	return &session{
		client: m.client(func(*http.Request) string { return `{"value":[]}` }),
		cfg:    Config{EnableTeams: true},
		items:  sampleItems(),
	}
}

// say runs a line typed at the prompt.
func say(t *testing.T, s *session, line string) string {
	t.Helper()
	message, err, ok := s.run(strings.Fields(line))
	if !ok {
		t.Fatalf("%q is not a verb", line)
	}
	if err != nil {
		return "Error: " + err.Error()
	}
	return message
}

func TestMarkingAndUndo(t *testing.T) {
	cases := []struct {
		line, message string
		writes        []string
		undone        []string
	}{
		{"done 2", "Marked as read: Deck", []string{"m2 read"}, []string{"m2 unread"}},
		{"done 1", "Marked as read: Sam", []string{"c1 markChatReadForUser"}, []string{"c1 markChatUnreadForUser"}},
		{"unmark 6", "Marked as unread: Old", []string{"m6 unread"}, []string{"m6 read"}},
		{"done sender 2", "Marked as read: 2 emails from Alex", []string{"m2 read", "m3 read"}, []string{"m2 unread", "m3 unread"}},
		{"done subject 3", "Marked as read: 2 emails about Deck", []string{"m2 read", "m3 read"}, []string{"m2 unread", "m3 unread"}},
		{"done focused", "Marked as read: 3 emails in Focused", []string{"m2 read", "m3 read", "m5 read"}, []string{"m2 unread", "m3 unread", "m5 unread"}},
		{"done other", "Marked as read: 1 email in Other", []string{"m4 read"}, []string{"m4 unread"}},
		{"done notices", "Marked as read: 1 meeting notice", []string{"m5 read"}, []string{"m5 unread"}},
		{"done lists", "Marked as read: 1 email from a mailing list", []string{"m4 read"}, []string{"m4 unread"}},
		{"done external", "Marked as read: 1 email from outside contoso.com", []string{"m4 read"}, []string{"m4 unread"}},
		{"flag 2", "Flagged: Deck", []string{"m2 flagged"}, []string{"m2 unflagged"}},
		{"flag sender 2", "Flagged: 2 emails from Alex", []string{"m2 flagged", "m3 flagged"}, []string{"m2 unflagged", "m3 unflagged"}},
		{"unflag sender 2", "Unflagged: 1 email from Alex", []string{"m6 unflagged"}, []string{"m6 flagged"}},
		{"unmark sender 2", "Marked as unread: 1 email from Alex", []string{"m6 unread"}, []string{"m6 read"}},
	}
	for _, c := range cases {
		t.Run(c.line, func(t *testing.T) {
			m := &mailbox{}
			s := sessionOf(m)
			if got := say(t, s, c.line); got != c.message {
				t.Errorf("said %q, want %q", got, c.message)
			}
			if !slices.Equal(m.log, c.writes) {
				t.Errorf("wrote %v, want %v", m.log, c.writes)
			}
			m.log = nil
			if got := say(t, s, "undo"); !strings.HasPrefix(got, "Undone: ") {
				t.Errorf("undo said %q", got)
			}
			if !slices.Equal(m.log, c.undone) {
				t.Errorf("undo wrote %v, want %v", m.log, c.undone)
			}
			if got := say(t, s, "undo"); got != "Nothing to undo." {
				t.Errorf("a second undo said %q", got)
			}
		})
	}
}

func TestVerbsRefuseWhatTheyCannotDo(t *testing.T) {
	m := &mailbox{}
	s := sessionOf(m)
	for _, line := range []string{
		"done 9", "done 0", "done", "done sender", "done sender 1", "done sender x", "done focused 2", "done everyone",
		"flag 1", "unflag 9", "delete 1", "delete", "move 2", "move 9 Archive", "thread 1",
		"copy 2", "copy sender 1", "copy chat 2", "restore", "restore mail", "restore calls today", "undo 2",
	} {
		if got := say(t, s, line); !strings.HasPrefix(got, "Error: ") {
			t.Errorf("%q said %q", line, got)
		}
	}
	if got := say(t, s, "flag notices"); got != "Flagged: 1 meeting notice" {
		t.Errorf("flag notices said %q", got)
	}
	if got := say(t, s, "flag notices"); got != "Nothing to change: no meeting notice in the list needs it." {
		t.Errorf("flagging again said %q", got)
	}
	if len(m.log) != 1 {
		t.Errorf("wrote %v", m.log)
	}
}

func TestABulkChangeGoesTwentyAtATimeAndKeepsWhatWorked(t *testing.T) {
	m := &mailbox{refuse: map[string]int{"n7": 404}}
	s := sessionOf(m)
	s.items = nil
	for i := range 45 {
		s.items = append(s.items, Item{Kind: "email", Email: &Email{ID: fmt.Sprintf("n%d", i), From: "Bot", FromAddress: "bot@example.com"}})
	}
	got := say(t, s, "done sender 1")
	if got != "Error: marked as read: 44 emails from Bot; 1 failed: refused" {
		t.Errorf("said %q", got)
	}
	if m.batches != 3 || len(m.log) != 44 {
		t.Errorf("%d batches, %d writes", m.batches, len(m.log))
	}
	if s.items[7].Email.IsRead || !s.items[8].Email.IsRead {
		t.Error("the list does not show which ones changed")
	}
	m.log = nil
	if got := say(t, s, "undo"); got != "Undone: marked as read, 44 emails from Bot" {
		t.Errorf("undo said %q", got)
	}
	if len(m.log) != 44 || slices.Contains(m.log, "n7 unread") {
		t.Errorf("undo wrote %d: %v", len(m.log), m.log)
	}
}

func TestABatchAsksAgainForWhatWasThrottled(t *testing.T) {
	var waits []time.Duration
	batchWait = func(d time.Duration) { waits = append(waits, d) }
	t.Cleanup(func() { batchWait = time.Sleep })

	asked := map[string]int{}
	client := fakeGraph(func(_ *http.Request, body string) (int, string) {
		var batch struct{ Requests []struct{ ID, URL string } }
		_ = json.Unmarshal([]byte(body), &batch)
		var answers []string
		for _, r := range batch.Requests {
			asked[r.URL]++
			status := 200
			if r.URL == "/b" && asked[r.URL] == 1 {
				status = 429
			}
			answers = append(answers, fmt.Sprintf(`{"id":%q,"status":%d,"headers":{"Retry-After":"2"}}`, r.ID, status))
		}
		return 200, `{"responses":[` + strings.Join(answers, ",") + `]}`
	})
	errs := client.batch([]batchRequest{{Method: "PATCH", URL: "/a"}, {Method: "PATCH", URL: "/b"}})
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("got %v", errs)
	}
	if asked["/a"] != 1 || asked["/b"] != 2 || !slices.Equal(waits, []time.Duration{2 * time.Second}) {
		t.Errorf("asked %v, waited %v", asked, waits)
	}
}

const folderList = `{"value":[
	{"id":"F1","displayName":"Projects","childFolders":[{"id":"F2","displayName":"Q3 Audit"},{"id":"F3","displayName":"Old"}]},
	{"id":"F4","displayName":"Clients","childFolders":[{"id":"F5","displayName":"Old"}]}]}`

func TestMoveAndDelete(t *testing.T) {
	cases := []struct{ line, message, to string }{
		{"delete 2", "Moved to Deleted Items: Deck", "deleteditems"},
		{"move 2 projects", "Moved to Projects: Deck", "F1"},
		{"move 2 q3 audit", "Moved to Projects/Q3 Audit: Deck", "F2"},
		{"move 2 clients/old", "Moved to Clients/Old: Deck", "F5"},
		{"move 2 archive", "Moved to Archive: Deck", "archive"},
	}
	for _, c := range cases {
		t.Run(c.line, func(t *testing.T) {
			m := &mailbox{}
			s := sessionOf(m)
			s.client = m.client(func(*http.Request) string { return folderList })
			if got := say(t, s, c.line); got != c.message {
				t.Errorf("said %q, want %q", got, c.message)
			}
			if s.items[1].Email.ID != "m2+" {
				t.Errorf("the row kept the id %q, which a move retires", s.items[1].Email.ID)
			}
			say(t, s, "undo")
			if want := []string{"m2 to " + c.to, "m2+ to INBOX"}; !slices.Equal(m.log, want) {
				t.Errorf("wrote %v, want %v", m.log, want)
			}
			if s.items[1].Email.ID != "m2++" || s.items[1].Email.FolderID != "INBOX" {
				t.Errorf("after undo: %+v", s.items[1].Email)
			}
		})
	}

	m := &mailbox{}
	s := sessionOf(m)
	s.client = m.client(func(*http.Request) string { return folderList })
	for line, part := range map[string]string{"move 2 old": "Projects/Old, Clients/Old", "move 2 nowhere": "no folder"} {
		if got := say(t, s, line); !strings.Contains(got, part) || !strings.HasPrefix(got, "Error: ") {
			t.Errorf("%q said %q", line, got)
		}
	}
	if len(m.log) != 0 {
		t.Errorf("wrote %v", m.log)
	}
}

// Links in Junk Email stay text and its attachments stay shut, so a row must
// learn that it left the folder or entered it.
func TestAMoveKeepsTheJunkMarkRight(t *testing.T) {
	m := &mailbox{}
	s := sessionOf(m)
	s.client = m.client(func(*http.Request) string { return `{"value":[{"id":"JUNK","displayName":"Junk Email"}]}` })
	say(t, s, "move 2 junk email")
	if !s.items[1].Email.Junk {
		t.Error("a message moved to Junk Email is not marked junk")
	}
	say(t, s, "move 2 inbox")
	if s.items[1].Email.Junk {
		t.Error("a message moved out of Junk Email is still marked junk")
	}
}

func TestUndoAfterAMoveFollowsTheNewID(t *testing.T) {
	m := &mailbox{}
	s := sessionOf(m)
	say(t, s, "done 2")
	say(t, s, "delete 2")
	say(t, s, "undo")
	say(t, s, "undo")
	want := []string{"m2 read", "m2 to deleteditems", "m2+ to INBOX", "m2++ unread"}
	if !slices.Equal(m.log, want) {
		t.Errorf("wrote %v, want %v", m.log, want)
	}
}

func TestAnUndoThatFailsCanBeTriedAgain(t *testing.T) {
	m := &mailbox{}
	s := sessionOf(m)
	say(t, s, "done sender 2")
	m.refuse = map[string]int{"m3": 500}
	if got := say(t, s, "undo"); !strings.HasPrefix(got, "Error: ") {
		t.Errorf("undo said %q", got)
	}
	m.refuse, m.log = nil, nil
	if got := say(t, s, "undo"); !strings.HasPrefix(got, "Undone: ") || !slices.Equal(m.log, []string{"m3 unread"}) {
		t.Errorf("trying again said %q and wrote %v", got, m.log)
	}
}

func TestThreadShowsTheConversationNewestFirst(t *testing.T) {
	var filter string
	m := &mailbox{}
	s := sessionOf(m)
	s.items[1].Email.ConversationID = "it's"
	s.client = m.client(func(r *http.Request) string {
		filter = r.URL.Query().Get("$filter")
		return `{"value":[
			{"id":"a","from":{"emailAddress":{"name":"Alex"}},"receivedDateTime":"2026-01-02T10:00:00Z","bodyPreview":"First\r\n\r\nline"},
			{"id":"b","from":{"emailAddress":{"name":"Jo"}},"receivedDateTime":"2026-01-03T10:00:00Z","bodyPreview":"Second"}]}`
	})
	got := say(t, s, "thread 2")
	if filter != "conversationId eq 'it''s'" {
		t.Errorf("asked for %q", filter)
	}
	if !strings.Contains(got, "2 messages") || !strings.Contains(got, "First line") || strings.Index(got, "Jo") > strings.Index(got, "Alex") {
		t.Errorf("said %q", got)
	}
}

func TestRestoreToday(t *testing.T) {
	now := time.Now()
	stamp := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339Nano) }
	read := func(r *http.Request) string {
		if strings.HasSuffix(r.URL.Path, "/chats") {
			if !strings.Contains(r.URL.Query().Get("$select"), "webUrl") {
				t.Error("the chat list does not ask for the link copy chat needs")
			}
			chat := func(id, from string, lastRead time.Duration) string {
				return fmt.Sprintf(`{"id":%q,"lastMessagePreview":{"createdDateTime":%q,"messageType":"message","from":{"user":{"id":%q,"displayName":"X"}}},"viewpoint":{"lastMessageReadDateTime":%q}}`,
					id, stamp(-time.Second), from, stamp(lastRead))
			}
			return `{"value":[` + strings.Join([]string{chat("read", "u1", 0), chat("unread", "u1", -time.Hour), chat("mine", "me", 0)}, ",") + `]}`
		}
		if f := r.URL.Query().Get("$filter"); !strings.HasPrefix(f, "receivedDateTime ge ") || !strings.HasSuffix(f, " and isRead eq true") {
			t.Errorf("asked for %q", f)
		}
		return `{"value":[{"id":"r1","isRead":true},{"id":"r2","isRead":true}]}`
	}
	m := &mailbox{}
	s := sessionOf(m)
	s.client = m.client(read)
	s.client.userID = "me"
	if got := say(t, s, "restore mail today"); got != "Marked as unread: 2 emails from today" {
		t.Errorf("mail said %q", got)
	}
	if got := say(t, s, "restore chat today"); got != "Marked as unread: 1 chat from today" {
		t.Errorf("chat said %q", got)
	}
	say(t, s, "undo")
	say(t, s, "undo")
	want := []string{"r1 unread", "r2 unread", "read markChatUnreadForUser", "read markChatReadForUser", "r1 read", "r2 read"}
	if !slices.Equal(m.log, want) {
		t.Errorf("wrote %v, want %v", m.log, want)
	}
}

func TestCopy(t *testing.T) {
	var copied string
	copyText = func(text string) error { copied = text; return nil }
	t.Cleanup(func() { copyText = systemCopy })
	s := sessionOf(&mailbox{})
	if got := say(t, s, "copy sender 2"); got != "Copied: alex@contoso.com" || copied != "alex@contoso.com" {
		t.Errorf("said %q, copied %q", got, copied)
	}
	if got := say(t, s, "copy chat 1"); got != "Copied: https://teams.example/c1" || copied != "https://teams.example/c1" {
		t.Errorf("said %q, copied %q", got, copied)
	}
}

func TestParseEmailReadsWhatTheVerbsGoBy(t *testing.T) {
	emails, err := parseEmails([]byte(`{"value":[{"id":"a","receivedDateTime":"2026-01-02T03:04:05Z","isRead":true,
		"from":{"emailAddress":{"name":"A","address":"a@x.com"}},"flag":{"flagStatus":"flagged"},"conversationId":"C","parentFolderId":"F",
		"inferenceClassification":"other","meetingMessageType":"meetingRequest","startDateTime":{"dateTime":"2026-01-05T15:00:00.0000000","timeZone":"UTC"},
		"internetMessageHeaders":[{"name":"list-unsubscribe","value":"<mailto:x>"}]}]}`), "")
	if err != nil {
		t.Fatal(err)
	}
	e := emails[0]
	if !e.IsRead || !e.Flagged || !e.MailingList || e.FromAddress != "a@x.com" || e.ConversationID != "C" || e.FolderID != "F" ||
		e.Classification != "other" || e.MeetingType != "meetingRequest" || !e.MeetingStart.Equal(time.Date(2026, 1, 5, 15, 0, 0, 0, time.UTC)) {
		t.Errorf("got %+v", e)
	}
}
