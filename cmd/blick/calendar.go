// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"encoding/json"
	"net/url"
	"time"
)

type Meeting struct {
	Subject   string
	Organizer string
	Location  string
	Start     time.Time
	End       time.Time
	IsOnline  bool
	IsAllDay  bool
	JoinURL   string
}

// graphTime is a time of day in a named zone, the form Graph gives event times
// in.
type graphTime struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

func (t graphTime) time() time.Time {
	loc, err := time.LoadLocation(t.TimeZone)
	if err != nil {
		loc = time.Local
	}
	parsed, _ := time.ParseInLocation("2006-01-02T15:04:05.0000000", t.DateTime, loc)
	return parsed
}

type calendarEvent struct {
	Subject   string `json:"subject"`
	Organizer struct {
		EmailAddress struct {
			Name string `json:"name"`
		} `json:"emailAddress"`
	} `json:"organizer"`
	Location struct {
		DisplayName string `json:"displayName"`
	} `json:"location"`
	Start          graphTime `json:"start"`
	End            graphTime `json:"end"`
	IsCancelled    bool      `json:"isCancelled"`
	ResponseStatus struct {
		Response string `json:"response"`
	} `json:"responseStatus"`
	IsOnlineMeeting bool `json:"isOnlineMeeting"`
	IsAllDay        bool `json:"isAllDay"`
	OnlineMeeting   struct {
		JoinURL string `json:"joinUrl"`
	} `json:"onlineMeeting"`
}

func (e calendarEvent) toMeeting() Meeting {
	return Meeting{
		Subject:   flatten(e.Subject, " "),
		Organizer: e.Organizer.EmailAddress.Name,
		Location:  flatten(e.Location.DisplayName, ", "),
		Start:     e.Start.time(),
		End:       e.End.time(),
		IsOnline:  e.IsOnlineMeeting,
		IsAllDay:  e.IsAllDay,
		JoinURL:   e.OnlineMeeting.JoinURL,
	}
}

const eventSelect = "subject,organizer,location,start,end,isOnlineMeeting,isAllDay,isCancelled,responseStatus,onlineMeeting"

// attended reports whether the event is a meeting the user may still go to:
// at a time of day, not cancelled and not declined.
func (e calendarEvent) attended() bool {
	return !e.IsAllDay && !e.IsCancelled && e.ResponseStatus.Response != "declined"
}

// coversDate reports whether an all-day meeting takes in the date of day.
// Graph gives such an event from midnight to midnight UTC of its dates,
// whatever zone they were booked in, so dates are compared rather than times.
func (m Meeting) coversDate(day time.Time) bool {
	date := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	return !m.Start.After(date) && m.End.After(date)
}

// NextMeeting returns the first meeting in the next 24 hours, one under way
// included, that the user may still go to, or nil.
func (g *GraphClient) NextMeeting() (*Meeting, error) {
	now := time.Now()
	endOfDay := now.Add(24 * time.Hour)

	query := url.Values{
		"startDateTime": {now.UTC().Format(time.RFC3339)},
		"endDateTime":   {endOfDay.UTC().Format(time.RFC3339)},
		"$top":          {"25"},
		"$orderby":      {"start/dateTime"},
		"$select":       {eventSelect},
	}

	data, err := g.get("/me/calendarView", query)
	if err != nil {
		return nil, err
	}

	var result struct {
		Value []calendarEvent `json:"value"`
	}

	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}

	for _, e := range result.Value {
		if e.attended() {
			m := e.toMeeting()
			return &m, nil
		}
	}
	return nil, nil
}

// TodaysMeetings returns every event on the user's calendar between local
// midnight today and local midnight tomorrow, ordered by start time. An
// all-day event is included on its own dates only. Past,
// current, and upcoming events are all included — the caller decides how to
// style them.
func (g *GraphClient) TodaysMeetings() ([]Meeting, error) {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	end := start.Add(24 * time.Hour)

	query := url.Values{
		"startDateTime": {start.UTC().Format(time.RFC3339)},
		"endDateTime":   {end.UTC().Format(time.RFC3339)},
		"$orderby":      {"start/dateTime"},
		"$top":          {"100"},
		"$select":       {eventSelect},
	}

	data, err := g.get("/me/calendarView", query)
	if err != nil {
		return nil, err
	}

	var result struct {
		Value []calendarEvent `json:"value"`
	}

	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}

	meetings := make([]Meeting, 0, len(result.Value))
	for _, e := range result.Value {
		m := e.toMeeting()
		if m.IsAllDay && !m.coversDate(now) {
			continue
		}
		meetings = append(meetings, m)
	}
	return meetings, nil
}
