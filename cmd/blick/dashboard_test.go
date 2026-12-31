// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fakeGraph is a client whose requests are answered by a function given the
// request and its body.
func fakeGraph(answer func(*http.Request, string) (int, string)) *GraphClient {
	return &GraphClient{
		tokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "t"}),
		httpClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			var body []byte
			if r.Body != nil {
				body, _ = io.ReadAll(r.Body)
			}
			status, text := answer(r, string(body))
			return &http.Response{StatusCode: status, Request: r, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
}

func TestAllUnreadEmailsReadsEveryPage(t *testing.T) {
	const unread = 230
	client := fakeGraph(func(r *http.Request, _ string) (int, string) {
		top, _ := strconv.Atoi(r.URL.Query().Get("$top"))
		skip, _ := strconv.Atoi(r.URL.Query().Get("$skip"))
		var rows []string
		for i := skip; i < min(skip+top, unread); i++ {
			rows = append(rows, fmt.Sprintf(`{"id":"m%d","receivedDateTime":"2026-01-02T03:04:05Z"}`, i))
		}
		return 200, `{"value":[` + strings.Join(rows, ",") + `]}`
	})
	all, err := client.AllUnreadEmails()
	if err != nil || len(all) != unread || all[unread-1].ID != "m229" {
		t.Fatalf("got %d messages, %v", len(all), err)
	}
	few, err := client.UnreadEmails()
	if err != nil || len(few) != dashboardEmailTop {
		t.Fatalf("the dashboard got %d messages, %v", len(few), err)
	}
}

func TestMarkUnreadPatchesIsReadFalse(t *testing.T) {
	var got string
	client := fakeGraph(func(r *http.Request, body string) (int, string) {
		got = r.Method + " " + r.URL.Path + " " + body
		return 200, "{}"
	})
	if err := client.MarkEmailUnread("m1"); err != nil {
		t.Fatal(err)
	}
	if want := `PATCH /v1.0/me/messages/m1 {"isRead":false}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestAFailedRefreshKeepsWhatWasShownUntilTheNextGoodOne(t *testing.T) {
	at := time.Date(2026, 1, 2, 14, 32, 0, 0, time.Local)
	offline := errors.New("offline")
	var b dashboard

	b.take(dashboardData{emailErr: offline}, at)
	if b.shown.emailErr == nil || b.banner() != "Could not load mail." {
		t.Errorf("a first refresh that failed: %q", b.banner())
	}

	b.take(dashboardData{emails: []Email{{ID: "m1"}}, unreadEmails: 3, meeting: &Meeting{Subject: "Standup"}}, at)
	if b.banner() != "" {
		t.Errorf("a good refresh has a banner: %q", b.banner())
	}

	b.take(dashboardData{emailErr: offline, meetingErr: offline, chats: []ChatMessage{{ChatID: "c1"}}}, at.Add(time.Hour))
	if len(b.shown.emails) != 1 || b.shown.unreadEmails != 3 || b.shown.meeting == nil || len(b.shown.chats) != 1 {
		t.Errorf("shown after a failure: %+v", b.shown)
	}
	if want := "Could not load the calendar or mail; showing what loaded at 2:32 PM."; b.banner() != want {
		t.Errorf("got %q, want %q", b.banner(), want)
	}

	b.take(dashboardData{}, at.Add(2*time.Hour))
	if b.banner() != "" || len(b.shown.emails) != 0 {
		t.Errorf("the banner outlived a good refresh: %q", b.banner())
	}
}
