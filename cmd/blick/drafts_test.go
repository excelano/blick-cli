// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
)

// typed answers a compose flow with one body.
type typed string

func (typed) readLine(string) (string, bool) { return "", false }
func (t typed) readBody() (string, bool)     { return string(t), true }

func TestDraftReadsBackAsItWasSaved(t *testing.T) {
	withTempHome(t)
	want := draft{
		To: []string{"a@example.com", "b@example.com"}, Cc: []string{"c@example.com"},
		Attach: []string{"/tmp/a: b.pdf"}, Subject: "Re: a thing", Body: "One\n\nTwo: three",
	}
	for range 2 {
		if _, err := saveDraftCopy(want); err != nil {
			t.Fatal(err)
		}
	}
	got, err := savedDrafts()
	if err != nil || len(got) != 2 || got[0].ID == got[1].ID {
		t.Fatalf("two drafts saved in one second: %+v, %v", got, err)
	}
	want.ID = got[0].ID
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
}

func TestDraftIDsStayInTheDraftsFolder(t *testing.T) {
	withTempHome(t)
	for _, id := range []string{"", "..", "../config", "/etc/passwd", "missing"} {
		if _, err := draftPath(id); err == nil {
			t.Errorf("%q named a draft", id)
		}
	}
}

func TestResumedDraftIsSentWithWhatWasAddedAndThenGone(t *testing.T) {
	withTempHome(t)
	path, err := saveDraftCopy(draft{To: []string{"a@example.com"}, Subject: "Subj", Body: "First"})
	if err != nil {
		t.Fatal(err)
	}
	var sent string
	client := fakeGraph(func(r *http.Request, body string) (int, string) {
		sent = body
		return 202, ""
	})
	if err := draftsCommand(client, []string{"resume", draftID(path)}, typed("Second")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent, `First\nSecond`) {
		t.Errorf("sent %s", sent)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the draft is still there")
	}
}

func TestResumedDraftThatFailsAgainIsKeptOnce(t *testing.T) {
	withTempHome(t)
	path, err := saveDraftCopy(draft{To: []string{"a@example.com"}, Subject: "Subj", Body: "First"})
	if err != nil {
		t.Fatal(err)
	}
	client := fakeGraph(func(*http.Request, string) (int, string) { return 503, "" })
	if err := draftsCommand(client, []string{"resume", draftID(path)}, typed("Second")); err == nil {
		t.Fatal("the send did not fail")
	}
	kept, err := savedDrafts()
	if err != nil || len(kept) != 1 || kept[0].Body != "First\nSecond" {
		t.Errorf("kept %+v, %v", kept, err)
	}
}
