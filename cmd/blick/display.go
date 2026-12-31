// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// ANSI escapes for the dashboard. Vars (not consts) so the NO_COLOR
// init can zero them out — no-color.org convention: any non-empty
// NO_COLOR env var suppresses all color output.
var (
	bold   = "\033[1m"
	dim    = "\033[2m"
	cyan   = "\033[36m"
	yellow = "\033[33m"
	orange = "\033[38;5;208m"
	green  = "\033[32m"
	red    = "\033[31m"
	reset  = "\033[0m"
)

func init() {
	if os.Getenv("NO_COLOR") != "" {
		bold, dim, cyan, yellow, orange, green, red, reset = "", "", "", "", "", "", "", ""
	}
}

// printRecipientLine renders one recipient header line, e.g.
// "  To: Alice, Bob, Carol". It omits the line when the list is empty
// so a message with no Cc, or a reply-all self-filtered down to nothing,
// doesn't show a stub.
func printRecipientLine(label string, rs []Recipient) {
	if len(rs) == 0 {
		return
	}
	names := make([]string, len(rs))
	for i, r := range rs {
		names[i] = r.Display()
	}
	fmt.Printf("  %s%s:%s %s\n", bold, label, reset, strings.Join(names, ", "))
}

func relativeTime(t time.Time) string {
	d := time.Since(t)

	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		m := int(d.Minutes())
		if m == 1 {
			return "1 min ago"
		}
		return fmt.Sprintf("%d min ago", m)
	case d < 24*time.Hour:
		h := int(d.Hours())
		if h == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", h)
	default:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "yesterday"
		}
		return fmt.Sprintf("%d days ago", days)
	}
}

func absoluteTime(t time.Time) string {
	now := time.Now()
	local := t.Local()

	if now.Year() == local.Year() && now.YearDay() == local.YearDay() {
		return local.Format("3:04 PM")
	}

	diff := local.Sub(now)
	if diff < 0 {
		diff = -diff
	}
	if diff < 7*24*time.Hour {
		return local.Format("Mon 3:04 PM")
	}
	return local.Format("Jan 2")
}

func untilTime(t time.Time) string {
	d := time.Until(t)
	if d < 0 {
		return "now"
	}

	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		m := int(d.Minutes())
		if m == 1 {
			return "in 1 min"
		}
		return fmt.Sprintf("in %d min", m)
	default:
		h := int(d.Hours())
		m := int(d.Minutes()) % 60
		if h == 0 {
			return fmt.Sprintf("in %d min", m)
		}
		if m == 0 {
			if h == 1 {
				return "in 1 hour"
			}
			return fmt.Sprintf("in %d hours", h)
		}
		return fmt.Sprintf("in %dh %dm", h, m)
	}
}

// flatten collapses a multi-line string onto one line by splitting on
// newlines, trimming each segment, and rejoining with sep. Outlook returns
// addresses in location.displayName as "Street\nCity, ST Zip\nCountry";
// passing sep=", " produces a properly punctuated single-line address.
// Use sep=" " for free-form text like meeting titles.
func flatten(s, sep string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var out []string
	for _, p := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, sep)
}

func truncate(s string, maxLen int) string {
	// Replace newlines with spaces for single-line display
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", "")
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}

func renderDashboard(d dashboardData, enableTeams bool) {
	fmt.Println()

	// Presence status line (initial open only; omitted when the fetch failed)
	if d.presence != nil {
		message := ""
		if m := d.presence.statusMessage(); m != "" {
			message = " — " + truncate(m, 60)
		}
		fmt.Printf("  %s●%s %s%s%s%s\n\n", presenceColor(d.presence.Availability), reset, bold, presenceLabel(*d.presence), reset, message)
	}

	// Meeting
	if d.meetingErr != nil {
		fmt.Printf("  📅 %sCould not load the calendar: %v%s\n\n", red, d.meetingErr, reset)
	} else if meeting := d.meeting; meeting != nil {
		timeColor := green
		until := untilTime(meeting.Start)
		left := time.Until(meeting.Start)
		if left < 15*time.Minute {
			timeColor = yellow
		}
		if left < 3*time.Minute && left >= 0 {
			timeColor = orange
			until = "Starting soon"
		}
		if left < 0 {
			timeColor = red
			until = "now"
		}

		location := ""
		if meeting.Location != "" {
			location = " — " + meeting.Location
		} else if meeting.IsOnline {
			location = " — Online"
		}

		fmt.Printf("  📅 %s%s%s — %s%s%s %s· %s%s%s\n\n",
			bold, meeting.Subject, reset,
			timeColor, until, reset,
			dim, absoluteTime(meeting.Start), location, reset)
	} else {
		fmt.Printf("  📅 %sNo upcoming meetings%s\n\n", dim, reset)
	}

	// Chats (shown above emails; numbered first)
	if !enableTeams {
		fmt.Printf("  💬 %sTeams disabled (set \"enable_teams\": true in config to enable)%s\n\n", dim, reset)
	} else if d.chatErr != nil {
		fmt.Printf("  💬 %sCould not load chats: %v%s\n\n", red, d.chatErr, reset)
	} else if len(d.chats) == 0 {
		fmt.Printf("  💬 %sNo unread chats%s\n\n", dim, reset)
	} else {
		fmt.Printf("  💬 %sunread chats (%d):%s\n", bold, len(d.chats), reset)
		printChatRows(d.chats)
		fmt.Println()
	}

	// Emails (numbered after chats)
	if d.emailErr != nil {
		fmt.Printf("  📧 %sCould not load emails: %v%s\n\n", red, d.emailErr, reset)
	} else if len(d.emails) == 0 {
		fmt.Printf("  📧 %sNo unread emails%s\n\n", dim, reset)
	} else {
		fmt.Printf("  📧 %s%s:%s\n", bold, unreadEmailsHeader(len(d.emails), d.unreadEmails), reset)
		printEmailRows(d.emails, len(d.chats))
		fmt.Println()
	}
}

// renderInbox draws the inbox history view — chats above emails, read
// included — sharing the row format and chats-first numbering with the
// dashboard so the same view/reply/done/attach verbs line up. emailsTruncated
// adds a note when the window overflowed inboxEmailTop.
func renderInbox(daysBack int, emails []Email, emailErr error, chats []ChatMessage, chatErr error, enableTeams, emailsTruncated, chatsTruncated bool) {
	fmt.Println()

	// The window always includes today, so it spans daysBack+1 calendar days.
	span := "today"
	switch total := daysBack + 1; {
	case total == 2:
		span = "today and yesterday"
	case total > 2:
		span = fmt.Sprintf("the last %d days", total)
	}
	fmt.Printf("  📥 %sInbox — %s%s %s(read included)%s\n\n", bold, span, reset, dim, reset)

	// Chats (numbered first)
	if !enableTeams {
		fmt.Printf("  💬 %sTeams disabled (set \"enable_teams\": true in config to enable)%s\n\n", dim, reset)
	} else if chatErr != nil {
		fmt.Printf("  💬 %sCould not load chats: %v%s\n\n", red, chatErr, reset)
	} else if len(chats) == 0 {
		fmt.Printf("  💬 %sNo chats in this window%s\n\n", dim, reset)
	} else {
		fmt.Printf("  💬 %schats (%d):%s\n", bold, len(chats), reset)
		printChatRows(chats)
		if chatsTruncated {
			fmt.Printf("    %s(showing the %d most recently active — older in-window chats may be omitted)%s\n", dim, len(chats), reset)
		}
		fmt.Println()
	}

	// Emails (numbered after chats)
	if emailErr != nil {
		fmt.Printf("  📧 %sCould not load emails: %v%s\n\n", red, emailErr, reset)
	} else if len(emails) == 0 {
		fmt.Printf("  📧 %sNo emails in this window%s\n\n", dim, reset)
	} else {
		fmt.Printf("  📧 %semails (%d):%s\n", bold, len(emails), reset)
		printEmailRows(emails, len(chats))
		if emailsTruncated {
			fmt.Printf("    %s(showing the %d most recent — narrow the window for older mail)%s\n", dim, len(emails), reset)
		}
		fmt.Println()
	}
}

// renderSearch draws mail search results — emails only, numbered from 1,
// sharing the row format with the dashboard and inbox so view/reply/done/
// attach/forward line up. desc is the KQL echoed back in the header.
func renderSearch(desc string, emails []Email, err error) {
	fmt.Println()
	fmt.Printf("  🔎 %sSearch — %s%s%s\n\n", bold, reset, desc, reset)

	if err != nil {
		fmt.Printf("  📧 %sSearch failed: %v%s\n\n", red, err, reset)
		return
	}
	if len(emails) == 0 {
		fmt.Printf("  📧 %sNo matches%s\n\n", dim, reset)
		return
	}
	fmt.Printf("  📧 %smatches (%d):%s\n", bold, len(emails), reset)
	printEmailRows(emails, 0)
	if len(emails) >= searchEmailTop {
		fmt.Printf("    %s(showing the first %d by relevance — refine the search for more)%s\n", dim, len(emails), reset)
	}
	fmt.Println()
}

// printChatRows prints the numbered chat lines shared by the dashboard and
// inbox views. Chats are always numbered from 1 — they lead both lists.
func printChatRows(chats []ChatMessage) {
	for i, c := range chats {
		fmt.Printf("    %s%d.%s %s — %q  %s(%s · %s)%s\n",
			cyan, i+1, reset,
			c.Topic,
			truncate(c.Preview, 40),
			dim, relativeTime(c.Sent), absoluteTime(c.Sent), reset)
	}
}

// printEmailRows prints the numbered email lines shared by the dashboard,
// inbox, and search views. offset is the count of chats printed before them,
// so the numbering continues past the chat block. Junk hits (search only)
// carry a marker so a rescued message is visibly flagged before you act on it.
func printEmailRows(emails []Email, offset int) {
	for i, e := range emails {
		clip := ""
		if e.HasAttachments {
			clip = " 📎"
		}
		if e.Flagged {
			clip += " " + orange + "⚑" + reset
		}
		if e.Junk {
			clip += " " + yellow + "[junk]" + reset
		}
		fmt.Printf("    %s%d.%s %s — %q%s  %s(%s · %s)%s\n",
			cyan, offset+i+1, reset,
			e.From,
			truncate(e.Subject, 50),
			clip,
			dim, relativeTime(e.Received), absoluteTime(e.Received), reset)
	}
}

func renderHelp() {
	rows := [][4]string{
		{"<N>", "view", "r", "refresh"},
		{"<N>r", "reply-all", "q", "quit"},
		{"<N>d", "done", "h", "help"},
	}
	fmt.Printf("  %sCommon commands:%s\n", bold, reset)
	for _, r := range rows {
		fmt.Printf("    %s%-8s%s %-18s %s%-8s%s %s\n",
			cyan, r[0], reset, r[1],
			cyan, r[2], reset, r[3])
	}
	fmt.Println()
}

func renderFullHelp() {
	fmt.Println()
	fmt.Printf("  %sCommands:%s\n\n", bold, reset)
	fmt.Printf("    %s%-8s  %-22s  %s%s\n", dim, "Short", "Long", "What it does", reset)
	rows := []struct{ short, long, desc string }{
		{"<N>", "view N", "Open the Nth item from the list"},
		{"<N>f", "view N full", "Open the Nth item with quoted history expanded"},
		{"<N>r", "reply N", "Reply-all to the Nth item (ed-style editor)"},
		{"<N>d", "done N", "Mark the Nth item as read"},
		{"", "unmark N", "Mark the Nth item as unread again"},
		{"", "flag N, unflag N", "Flag the Nth email for follow-up, or take the flag off"},
		{"", "done sender N", "Mark a group read; flag, unflag and unmark take these too:"},
		{"", "", "sender N, subject N, focused, other, notices, lists, external"},
		{"", "delete N", "Move the Nth email to Deleted Items"},
		{"", "move N <folder>", "Move the Nth email to a folder"},
		{"", "undo", "Take back the last mark, flag, move or restore"},
		{"", "restore mail today", "Mark today's read email unread again (or: chat)"},
		{"", "thread N", "Show the Nth email's whole conversation"},
		{"", "copy sender N", "Copy the sender's address, or a chat's link: copy chat N"},
		{"", "forward N", "Forward the Nth email to new recipients"},
		{"", "attach N", "List attachments on the Nth item (save/open <#>)"},
		{"i", "inbox [N]", "Today's chats & emails, read included (N days back)"},
		{"", "search ...", "Search mail: --from, --subject, --text, or bare words"},
		{"e <c>", "email <c>", "Compose a new email (--cc, --bcc, --attach)"},
		{"c <c>", "chat <c>", "Send a 1:1 or group Teams chat (--topic for group)"},
		{"", "drafts", "List messages kept when a send failed (resume/delete <id>)"},
		{"r", "refresh", "Reload the dashboard"},
		{"", "mail all", "Reload it with every unread email listed"},
		{"t", "today", "Show today's calendar, its meetings numbered m1, m2 and on"},
		{"", "conflicts", "List the meetings today that overlap"},
		{"", "accept N or mN", "Answer an invitation or a meeting (or: tentative, decline)"},
		{"", "late mN", "Tell a meeting's organizer you are running late"},
		{"j", "join", "Open the current or next online meeting in the browser"},
		{"p", "presence [state] [30m]", "Set Teams presence (available/busy/dnd/brb/away/offline)"},
		{"", "dnd [30m]", "Set Do Not Disturb, for a time if one is given"},
		{"", "status [set ...|clear]", "Show, set or clear the Teams status message"},
		{"", "ooo [on|off]", "Show or switch Outlook's automatic replies"},
		{"x", "exit", "Mark all items as read & quit"},
		{"h", "help", "Show this help"},
		{"q", "quit", "Quit"},
	}
	for _, r := range rows {
		fmt.Printf("    %s%-8s%s  %s%-22s%s  %s\n",
			cyan, r.short, reset,
			cyan, r.long, reset,
			r.desc)
	}
	fmt.Println()
}

// todayText lays out today's meetings, given in the order inOrder puts them,
// with their numbers where a verb can use them.
func todayText(meetings []Meeting, numbered bool) string {
	var out strings.Builder
	now := time.Now()
	fmt.Fprintf(&out, "\n%s%s%s\n\n", bold, now.Format("Monday, January 2, 2006"), reset)
	if len(meetings) == 0 {
		fmt.Fprintf(&out, "%sNo meetings today%s\n", dim, reset)
		return out.String()
	}

	conflicted := map[int]bool{}
	for _, pair := range conflicts(meetings) {
		conflicted[pair[0]], conflicted[pair[1]] = true, true
	}
	var scheduled time.Duration
	for i, m := range meetings {
		number := ""
		if numbered {
			number = fmt.Sprintf("%s%4s%s", cyan, fmt.Sprintf("m%d", i+1), reset)
		}
		subject := m.Subject
		switch {
		case m.IsCancelled:
			subject += " · cancelled"
		case m.Response == "declined":
			subject += " · declined"
		}
		if m.IsAllDay {
			fmt.Fprintf(&out, "%s  %s%-19s%s  %s\n", number, dim, "all day", reset, subject)
			continue
		}
		if m.attended() {
			scheduled += m.End.Sub(m.Start)
		}

		style := ""
		switch {
		case m.End.Before(now) || !m.attended():
			style = dim
		case !m.Start.After(now):
			style = bold
			subject += " · now"
		}
		where := m.Location
		if m.IsOnline {
			where = "Online"
		}
		times := fmt.Sprintf("%8s – %-8s", m.Start.Local().Format("3:04 PM"), m.End.Local().Format("3:04 PM"))
		line := strings.TrimRight(fmt.Sprintf("  %-19s  %-30s  %s", times, subject, where), " ")
		fmt.Fprintf(&out, "%s%s%s%s", number, style, line, reset)
		if conflicted[i] {
			fmt.Fprintf(&out, "  %s⚠ overlaps%s", yellow, reset)
		}
		out.WriteString("\n")
	}

	noun := "events"
	if len(meetings) == 1 {
		noun = "event"
	}
	fmt.Fprintf(&out, "\n%s%d %s · %s scheduled%s\n", dim, len(meetings), noun, formatDuration(scheduled), reset)
	return out.String()
}

func formatDuration(d time.Duration) string {
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if h == 0 {
		return fmt.Sprintf("%dm", m)
	}
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

// unreadEmailsHeader heads the dashboard's email list, saying so when the list
// shows fewer than the Inbox holds unread.
func unreadEmailsHeader(shown, total int) string {
	if total > shown {
		return fmt.Sprintf("unread emails (%d, showing %d; mail all lists the rest)", total, shown)
	}
	return fmt.Sprintf("unread emails (%d)", shown)
}
