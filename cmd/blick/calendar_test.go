// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// eventJSON is a calendar event as Graph sends it, with times in UTC.
func eventJSON(subject string, start, end time.Time, extra string) string {
	const layout = "2006-01-02T15:04:05.0000000"
	return fmt.Sprintf(`{"id":%q,"subject":%q,"start":{"dateTime":%q,"timeZone":"UTC"},"end":{"dateTime":%q,"timeZone":"UTC"}%s}`,
		"id-"+subject, subject, start.UTC().Format(layout), end.UTC().Format(layout), extra)
}

func calendarOf(events ...string) *GraphClient {
	return fakeGraph(func(*http.Request, string) (int, string) {
		return 200, `{"value":[` + strings.Join(events, ",") + `]}`
	})
}

func TestNextMeetingPassesOverWhatTheUserWillNotJoin(t *testing.T) {
	now := time.Now()
	soon, later := now.Add(time.Hour), now.Add(2*time.Hour)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	client := calendarOf(
		eventJSON("Holiday", day, day.AddDate(0, 0, 1), `,"isAllDay":true`),
		eventJSON("Dropped", soon, later, `,"isCancelled":true`),
		eventJSON("Refused", soon, later, `,"responseStatus":{"response":"declined"}`),
		eventJSON("Standup", soon, later, ""),
	)
	m, err := client.NextMeeting()
	if err != nil || m == nil || m.Subject != "Standup" {
		t.Fatalf("got %+v, %v", m, err)
	}
}

func TestTodayShowsOnlyAllDayEventsOfToday(t *testing.T) {
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	allDay := `,"isAllDay":true`
	client := calendarOf(
		eventJSON("Yesterday", day.AddDate(0, 0, -1), day, allDay),
		eventJSON("Today", day, day.AddDate(0, 0, 1), allDay),
		eventJSON("All week", day.AddDate(0, 0, -2), day.AddDate(0, 0, 3), allDay),
		eventJSON("Tomorrow", day.AddDate(0, 0, 1), day.AddDate(0, 0, 2), allDay),
	)
	meetings, err := client.TodaysMeetings()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range meetings {
		got = append(got, m.Subject)
	}
	if strings.Join(got, ",") != "Today,All week" {
		t.Errorf("got %v", got)
	}
}
