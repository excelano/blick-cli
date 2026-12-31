// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"fmt"
	"strings"
	"time"
)

// dashboard is the dashboard as it was last shown: what loaded, when the last
// whole refresh was, and what the latest one could not load.
type dashboard struct {
	shown  dashboardData
	loaded time.Time
	failed []string
}

// refresh fetches and renders the dashboard and answers its items in the
// order they are numbered. Presence is worth a fetch on the first open only,
// so re-running the dashboard does not keep re-reading it.
func (b *dashboard) refresh(client *GraphClient, enableTeams bool, want dashboardFetch) []Item {
	b.take(fetchDashboard(client, enableTeams, want), time.Now())
	if banner := b.banner(); banner != "" {
		fmt.Printf("\n  %s%s%s\n", red, banner, reset)
	}
	renderDashboard(b.shown, enableTeams)
	b.markPrompt()

	// Chats are numbered ahead of emails, matching renderDashboard's order.
	var items []Item
	for i := range b.shown.chats {
		items = append(items, Item{Kind: "chat", Chat: &b.shown.chats[i]})
	}
	for i := range b.shown.emails {
		items = append(items, Item{Kind: "email", Email: &b.shown.emails[i]})
	}
	return items
}

// take makes a fetch the one shown. A part that did not load keeps what it
// last held, when there has been a whole refresh to keep it from.
func (b *dashboard) take(d dashboardData, now time.Time) {
	b.failed = nil
	keep := !b.loaded.IsZero()
	if d.meetingErr != nil {
		b.failed = append(b.failed, "the calendar")
		if keep {
			d.meeting, d.meetingErr = b.shown.meeting, nil
		}
	}
	if d.chatErr != nil {
		b.failed = append(b.failed, "chats")
		if keep {
			d.chats, d.chatErr = b.shown.chats, nil
		}
	}
	if d.emailErr != nil {
		b.failed = append(b.failed, "mail")
		if keep {
			d.emails, d.unreadEmails, d.emailErr = b.shown.emails, b.shown.unreadEmails, nil
		}
	}
	if len(b.failed) == 0 {
		b.loaded = now
	}
	b.shown = d
}

// banner says what the latest refresh could not load, and is empty when it
// loaded everything.
func (b *dashboard) banner() string {
	if len(b.failed) == 0 {
		return ""
	}
	what := "Could not load " + strings.Join(b.failed, " or ")
	if b.loaded.IsZero() {
		return what + "."
	}
	return fmt.Sprintf("%s; showing what loaded at %s.", what, b.loaded.Local().Format("3:04 PM"))
}

// markPrompt keeps a failed refresh in sight after the banner has scrolled
// away, by saying so in the prompt until a refresh loads everything.
func (b *dashboard) markPrompt() {
	if rl == nil {
		return
	}
	promptConfig.Prompt = replPrompt(len(b.failed) > 0)
	rl.SetPrompt(promptConfig.Prompt)
}
