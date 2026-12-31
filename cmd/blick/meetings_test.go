// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func noon() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.Local)
}

func TestConflicts(t *testing.T) {
	at := func(from, to int) Meeting {
		return Meeting{Start: noon().Add(time.Duration(from) * time.Minute), End: noon().Add(time.Duration(to) * time.Minute)}
	}
	declined, allDay, cancelled := at(0, 60), at(0, 60), at(0, 60)
	declined.Response, allDay.IsAllDay, cancelled.IsCancelled = "declined", true, true
	meetings := []Meeting{at(0, 60), at(60, 90), at(30, 45), declined, allDay, cancelled, at(80, 100)}
	if got := fmt.Sprint(conflicts(meetings)); got != "[[0 2] [1 6]]" {
		t.Errorf("got %s", got)
	}
}

// The parts of an Outlook meeting ID: an occurrence's holds its date.
const (
	uidHead = "040000008200E00074C5B7101A82E008"
	uidTail = "00000000A0B1C2D3E4F50000000000000000100000001234567890ABCDEF"
)

type calendarFake struct {
	events []string
	uid    string
	posts  []string
}

func (c *calendarFake) session() *session {
	client := fakeGraph(func(r *http.Request, body string) (int, string) {
		path := strings.TrimPrefix(r.URL.Path, "/v1.0")
		switch {
		case r.Method != "GET":
			c.posts = append(c.posts, r.Method+" "+path+" "+body)
			return 200, `{"id":"chat1"}`
		case path == "/me/people":
			return 200, `{"value":[{"id":"u-tony","scoredEmailAddresses":[{"address":"tony@contoso.com"}]}]}`
		case strings.HasPrefix(path, "/me/messages/"):
			if c.uid == "" {
				return 200, `{"id":"m1"}`
			}
			raw, _ := hex.DecodeString(c.uid)
			return 200, fmt.Sprintf(`{"singleValueExtendedProperties":[{"value":%q}]}`, base64.StdEncoding.EncodeToString(raw))
		}
		return 200, `{"value":[` + strings.Join(c.events, ",") + `]}`
	})
	client.userID, client.userMail = "me", "me@contoso.com"
	return &session{client: client, cfg: Config{EnableTeams: true, EnableRSVP: true}}
}

const fromTony = `,"organizer":{"emailAddress":{"name":"Tony","address":"tony@contoso.com"}}`

func TestAnsweringAMeetingFromToday(t *testing.T) {
	c := &calendarFake{events: []string{
		eventJSON("Standup", noon(), noon().Add(time.Hour), fromTony+`,"type":"occurrence","seriesMasterId":"master"`),
		eventJSON("Mine", noon(), noon().Add(time.Hour), `,"isOrganizer":true`),
	}}
	s := c.session()
	if got := say(t, s, "accept m1"); !strings.Contains(got, "today") || !strings.HasPrefix(got, "Error: ") {
		t.Errorf("before today was listed it said %q", got)
	}
	if err := s.loadToday(); err != nil {
		t.Fatal(err)
	}
	invite := &Email{ID: "e1", Subject: "Updated invitation: Standup @ Thu 12pm", MeetingType: "meetingRequest", MeetingStart: noon()}
	other := &Email{ID: "e2", Subject: "Standup", MeetingType: "meetingRequest", MeetingStart: noon().AddDate(0, 0, 1)}
	s.items = []Item{{Kind: "email", Email: invite}, {Kind: "email", Email: other}}

	for verb, want := range map[string]struct{ said, action string }{
		"accept":    {"Accepted: Standup", "accept"},
		"tentative": {"Tentatively accepted: Standup", "tentativelyAccept"},
		"decline":   {"Declined: Standup", "decline"},
	} {
		c.posts, invite.IsRead = nil, false
		if got := say(t, s, verb+" m1"); got != want.said {
			t.Errorf("%s said %q", verb, got)
		}
		if len(c.posts) != 2 || c.posts[0] != "POST /me/events/id-Standup/"+want.action+` {"sendResponse":true}` || !strings.HasPrefix(c.posts[1], "PATCH /me/messages/e1 ") {
			t.Errorf("%s sent %v", verb, c.posts)
		}
	}
	if !invite.IsRead || other.IsRead {
		t.Error("answering did not mark that invitation alone as read")
	}
	c.posts = nil
	for _, line := range []string{"accept m2", "accept m3", "accept", "accept m1 now", "late m2", "late", "late 1"} {
		if got := say(t, s, line); !strings.HasPrefix(got, "Error: ") {
			t.Errorf("%q said %q", line, got)
		}
	}
	s.cfg.EnableRSVP = false
	if got := say(t, s, "accept m1"); !strings.Contains(got, "enable_rsvp") {
		t.Errorf("without the opt-in it said %q", got)
	}
	if len(c.posts) != 0 {
		t.Errorf("sent %v", c.posts)
	}
}

func TestAnsweringAnInvitation(t *testing.T) {
	start := noon()
	date := fmt.Sprintf("%04X%02X%02X", start.Year(), int(start.Month()), start.Day())
	series, occurrence := uidHead+"00000000"+uidTail, uidHead+date+uidTail
	event := func(id, uid, extra string) string {
		return strings.Replace(eventJSON("Sync", start, start.Add(time.Hour), fmt.Sprintf(`,"iCalUId":%q%s`, uid, extra)), "id-Sync", id, 1)
	}
	decoy := event("decoy", uidHead+"00000000"+strings.Replace(uidTail, "A0B1", "FFFF", 1), "")
	repeating := `,"type":"occurrence","seriesMasterId":"master"`
	cases := []struct {
		name, uid string
		event     string
		said, id  string
	}{
		{"a single meeting", series, event("single", strings.ToLower(series), ""), "Accepted: Sync", "single"},
		{"a series", series, event("one", occurrence, repeating), "Accepted: Sync (the whole series)", "master"},
		{"one meeting of a series", occurrence, event("one", occurrence, repeating), "Accepted: Sync", "one"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &calendarFake{events: []string{decoy, tc.event}, uid: tc.uid}
			s := c.session()
			invite := &Email{ID: "m1", Subject: "Sync", MeetingType: "meetingRequest", MeetingStart: start}
			s.items = []Item{{Kind: "email", Email: invite}}
			if got := say(t, s, "accept 1"); got != tc.said {
				t.Errorf("said %q, want %q", got, tc.said)
			}
			if len(c.posts) == 0 || !strings.HasPrefix(c.posts[0], "POST /me/events/"+tc.id+"/accept ") || !invite.IsRead {
				t.Errorf("sent %v", c.posts)
			}
		})
	}

	c := &calendarFake{events: []string{decoy}, uid: series}
	s := c.session()
	s.items = []Item{
		{Kind: "email", Email: &Email{ID: "m1", Subject: "Sync", MeetingType: "meetingRequest", MeetingStart: start}},
		{Kind: "email", Email: &Email{ID: "m2", Subject: "Lunch?"}},
	}
	for _, line := range []string{"accept 1", "accept 2"} {
		if got := say(t, s, line); !strings.HasPrefix(got, "Error: ") {
			t.Errorf("%q said %q", line, got)
		}
	}
	if len(c.posts) != 0 {
		t.Errorf("answered %v", c.posts)
	}

	// Invitations from outside Outlook have no such ID to go by.
	c = &calendarFake{events: []string{event("plain", "abc@google.com", "")}}
	s = c.session()
	s.items = []Item{{Kind: "email", Email: &Email{ID: "m1", Subject: "Invitation: Sync", MeetingType: "meetingRequest", MeetingStart: start}}}
	if got := say(t, s, "accept 1"); got != "Accepted: Sync" {
		t.Errorf("an invitation without an ID said %q", got)
	}
}

func TestLateTellsTheOrganizer(t *testing.T) {
	c := &calendarFake{events: []string{eventJSON("R&D sync", noon(), noon().Add(time.Hour), fromTony)}}
	s := c.session()
	if err := s.loadToday(); err != nil {
		t.Fatal(err)
	}
	if got := say(t, s, "late m1"); got != `Told Tony: Running a few minutes late to "R&D sync".` {
		t.Errorf("said %q", got)
	}
	last := c.posts[len(c.posts)-1]
	if !strings.HasPrefix(last, "POST /me/chats/chat1/messages ") || !strings.Contains(last, "Running a few minutes late to") {
		t.Errorf("sent %v", c.posts)
	}
	c.posts = nil
	s.cfg.EnableTeams = false
	if got := say(t, s, "late m1"); !strings.HasPrefix(got, "Error: ") || len(c.posts) != 0 {
		t.Errorf("with Teams off it said %q and sent %v", got, c.posts)
	}
}

func TestAnswersNeedTheirOwnPermission(t *testing.T) {
	scopes := func(cfg Config) string { return " " + strings.Join(getScopes(cfg), " ") + " " }
	if s := scopes(Config{}); !strings.Contains(s, " Calendars.Read ") || strings.Contains(s, "Calendars.ReadWrite") {
		t.Errorf("without the opt-in: %s", s)
	}
	if s := scopes(Config{EnableRSVP: true}); !strings.Contains(s, " Calendars.ReadWrite ") {
		t.Errorf("with the opt-in: %s", s)
	}
}

func TestConflictsVerb(t *testing.T) {
	c := &calendarFake{events: []string{
		eventJSON("Holiday", time.Date(noon().Year(), noon().Month(), noon().Day(), 0, 0, 0, 0, time.UTC), time.Date(noon().Year(), noon().Month(), noon().Day()+1, 0, 0, 0, 0, time.UTC), `,"isAllDay":true`),
		eventJSON("Standup", noon(), noon().Add(time.Hour), ""),
		eventJSON("Demo", noon().Add(30*time.Minute), noon().Add(time.Hour), ""),
	}}
	s := c.session()
	got := say(t, s, "conflicts")
	for _, part := range []string{"m2", "Standup", "m3", "Demo", "12:30 PM – 1:00 PM"} {
		if !strings.Contains(got, part) {
			t.Errorf("said %q, without %q", got, part)
		}
	}
	c.events = c.events[:2]
	if got := say(t, s, "conflicts"); got != "No meetings overlap today." {
		t.Errorf("said %q", got)
	}
}
