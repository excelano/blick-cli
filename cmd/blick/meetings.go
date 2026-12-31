// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const rsvpPermission = "Calendars.ReadWrite"

// answer is one way to answer a meeting: its Graph action, the response the
// meeting has afterwards and what the user is told.
type answer struct{ action, response, said string }

var answers = map[string]answer{
	"accept":    {"accept", "accepted", "Accepted"},
	"tentative": {"tentativelyAccept", "tentativelyAccepted", "Tentatively accepted"},
	"decline":   {"decline", "declined", "Declined"},
}

// inOrder puts all-day meetings first, which is how today lists and numbers
// them.
func inOrder(meetings []Meeting) []Meeting {
	ordered := slices.Clone(meetings)
	slices.SortStableFunc(ordered, func(a, b Meeting) int {
		switch {
		case a.IsAllDay == b.IsAllDay:
			return 0
		case a.IsAllDay:
			return -1
		}
		return 1
	})
	return ordered
}

// attended reports whether the user may still go to the meeting at a time of
// day: it is not cancelled, not declined and not all day.
func (m Meeting) attended() bool {
	return !m.IsAllDay && !m.IsCancelled && m.Response != "declined"
}

// conflicts answers the places of each two meetings that overlap.
func conflicts(meetings []Meeting) [][2]int {
	var pairs [][2]int
	for i, a := range meetings {
		for j, b := range meetings[i+1:] {
			if a.attended() && b.attended() && a.Start.Before(b.End) && b.Start.Before(a.End) {
				pairs = append(pairs, [2]int{i, i + 1 + j})
			}
		}
	}
	return pairs
}

// loadToday reads today's meetings and numbers them m1, m2 and on.
func (s *session) loadToday() error {
	meetings, err := s.client.TodaysMeetings()
	if err != nil {
		return err
	}
	s.meetings = inOrder(meetings)
	return nil
}

func (s *session) today(args []string) (string, error) {
	if len(args) > 0 {
		return "", fmt.Errorf("usage: today")
	}
	if err := s.loadToday(); err != nil {
		return "", err
	}
	return todayText(s.meetings, true), nil
}

func (s *session) conflicts(args []string) (string, error) {
	if len(args) > 0 {
		return "", fmt.Errorf("usage: conflicts")
	}
	if err := s.loadToday(); err != nil {
		return "", err
	}
	return conflictsText(s.meetings, true), nil
}

// conflictsText lists the overlapping meetings in pairs, with their numbers
// where a verb can use them.
func conflictsText(meetings []Meeting, numbered bool) string {
	pairs := conflicts(meetings)
	if len(pairs) == 0 {
		return "No meetings overlap today."
	}
	line := func(i int) string {
		m := meetings[i]
		number := ""
		if numbered {
			number = fmt.Sprintf("%sm%d%s  ", cyan, i+1, reset)
		}
		return fmt.Sprintf("%s%s  %s", number, timeRange(m.Start, m.End), m.Subject)
	}
	blocks := make([]string, len(pairs))
	for n, p := range pairs {
		a, b := meetings[p[0]], meetings[p[1]]
		from, to := a.Start, a.End
		if b.Start.After(from) {
			from = b.Start
		}
		if b.End.Before(to) {
			to = b.End
		}
		blocks[n] = fmt.Sprintf("%s\n%s\n  %soverlap %s%s", line(p[0]), line(p[1]), yellow, timeRange(from, to), reset)
	}
	return strings.Join(blocks, "\n\n")
}

func timeRange(from, to time.Time) string {
	return from.Local().Format("3:04 PM") + " – " + to.Local().Format("3:04 PM")
}

// meeting answers the meeting a user named as today numbered it.
func (s *session) meeting(number string) (*Meeting, error) {
	digits, ok := strings.CutPrefix(number, "m")
	n, err := strconv.Atoi(digits)
	if !ok || err != nil {
		return nil, fmt.Errorf("not a meeting: %q (today numbers them m1, m2 and on)", number)
	}
	if s.meetings == nil {
		return nil, fmt.Errorf("list the meetings with today first, which numbers them")
	}
	if n < 1 || n > len(s.meetings) {
		return nil, fmt.Errorf("no meeting m%d in today's list", n)
	}
	return &s.meetings[n-1], nil
}

// late handles `late mN`, a Teams chat to the meeting's organizer.
func (s *session) late(args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("usage: late mN, with the number today gives the meeting")
	}
	if !s.cfg.EnableTeams {
		return "", fmt.Errorf("Teams is disabled in your config")
	}
	m, err := s.meeting(args[0])
	if err != nil {
		return "", err
	}
	if m.IsOrganizer || strings.EqualFold(m.OrganizerMail, s.client.userMail) {
		return "", fmt.Errorf("you organize %q yourself", m.Subject)
	}
	if m.OrganizerMail == "" {
		return "", fmt.Errorf("Microsoft did not say who organizes %q", m.Subject)
	}
	userID, err := s.client.LookupUserID(m.OrganizerMail)
	if err != nil {
		return "", err
	}
	chatID, err := s.client.EnsureOneOnOneChat(userID)
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("Running a few minutes late to \"%s\".", m.Subject)
	if err := s.client.SendChatMessage(chatID, text); err != nil {
		return "", err
	}
	return "Told " + (Recipient{Name: m.Organizer, Address: m.OrganizerMail}).Display() + ": " + text, nil
}

// answer handles accept, tentative and decline, for a meeting today numbered
// or for an invitation in the list. The invitation is marked read either way.
func (s *session) answer(verb string, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("usage: %s N for an invitation, or %s mN for a meeting today lists", verb, verb)
	}
	if !s.cfg.EnableRSVP {
		return "", fmt.Errorf("answering meetings needs one more permission, %s. Set \"enable_rsvp\": true in config.json, run `blick logout`, then blick again to grant it", rsvpPermission)
	}
	a := answers[verb]
	if strings.HasPrefix(args[0], "m") {
		m, err := s.meeting(args[0])
		if err != nil {
			return "", err
		}
		if err := s.client.respond(*m, m.ID, a); err != nil {
			return "", err
		}
		m.Response = a.response
		for _, item := range s.items {
			if item.Kind == "email" && m.invitedBy(item.Email) {
				s.readInvitation(item)
			}
		}
		return a.said + ": " + m.Subject, nil
	}

	item, err := s.item(args[0])
	if err != nil {
		return "", err
	}
	if item.Kind != "email" || item.Email.MeetingType != "meetingRequest" {
		return "", fmt.Errorf("item %s is not an invitation", args[0])
	}
	m, series, err := s.client.invitedTo(s.messageID(item.Email), item.Email)
	if err != nil {
		return "", err
	}
	id, note := m.ID, ""
	if series {
		id, note = m.SeriesMasterID, " (the whole series)"
	}
	if err := s.client.respond(m, id, a); err != nil {
		return "", err
	}
	s.readInvitation(item)
	return a.said + ": " + m.Subject + note, nil
}

// readInvitation marks an answered invitation read. The answer has gone out by
// then, so a failure only leaves the message unread.
func (s *session) readInvitation(item Item) {
	if !item.Email.IsRead {
		_, _, _ = s.send(markedRead, []Item{item})
	}
}

// invitedBy reports whether the email is the invitation to this meeting: it is
// for the same time and has the title in its subject, where many calendars put
// words around it.
func (m Meeting) invitedBy(e *Email) bool {
	return e.MeetingType == "meetingRequest" && m.Subject != "" && m.Start.Equal(e.MeetingStart) &&
		strings.Contains(strings.ToLower(flatten(e.Subject, " ")), strings.ToLower(m.Subject))
}

func (g *GraphClient) respond(m Meeting, eventID string, a answer) error {
	if m.IsOrganizer {
		return fmt.Errorf("you organize %q yourself", m.Subject)
	}
	_, err := g.post("/me/events/"+eventID+"/"+a.action, map[string]bool{"sendResponse": true})
	return permissionHint(err, rsvpPermission)
}

// invitedTo finds the calendar event of an invitation, and whether it invites
// to the whole series the event belongs to. Asking Graph for the message's own
// event gives an empty stub for a future one, so the event is looked for at the
// time the invitation names, by the meeting ID both hold. An invitation from
// outside Outlook can lack that ID, and its subject stands in.
func (g *GraphClient) invitedTo(messageID string, e *Email) (m Meeting, series bool, err error) {
	uid, err := g.inviteUID(messageID)
	if err != nil {
		return Meeting{}, false, err
	}
	events, err := g.eventsBetween(e.MeetingStart, e.MeetingStart.Add(time.Minute))
	if err != nil {
		return Meeting{}, false, err
	}
	whole, date := splitUID(uid)
	for _, event := range events {
		m := event.toMeeting()
		if uid != "" {
			if found, _ := splitUID(m.ICalUID); found != whole {
				continue
			}
		} else if !m.invitedBy(e) {
			continue
		}
		return m, m.SeriesMasterID != "" && date == "", nil
	}
	return Meeting{}, false, fmt.Errorf("the meeting %q is not in your calendar", e.Subject)
}

// inviteUID reads the meeting ID an invitation holds, in the form Graph gives
// an event's iCalUId, and "" when it has none.
func (g *GraphClient) inviteUID(messageID string) (string, error) {
	data, err := g.get("/me/messages/"+messageID, url.Values{
		"$select": {"id"},
		"$expand": {"singleValueExtendedProperties($filter=id eq 'Binary {6ED8DA90-450B-101B-98DA-00AA003F1305} Id 0x3')"},
	})
	if err != nil {
		return "", err
	}
	var message struct {
		Properties []struct {
			Value string `json:"value"`
		} `json:"singleValueExtendedProperties"`
	}
	if err := json.Unmarshal(data, &message); err != nil {
		return "", err
	}
	if len(message.Properties) == 0 {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(message.Properties[0].Value)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%X", raw), nil
}

// splitUID splits an Outlook meeting ID into what every meeting of a series
// shares and the date that tells one of them apart, "" for the series itself.
// The date is the four bytes after the first sixteen.
func splitUID(uid string) (series, date string) {
	uid = strings.ToUpper(uid)
	if len(uid) < 40 || !strings.HasPrefix(uid, "040000008200E00074C5B7101A82E008") {
		return uid, ""
	}
	date = uid[32:40]
	if date == "00000000" {
		date = ""
	}
	return uid[:32] + uid[40:], date
}
