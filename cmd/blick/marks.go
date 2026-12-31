// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"fmt"
	"strings"
)

// marking is one of the marks a message or chat can be given and lose again.
type marking struct {
	said string // "Marked as read"
	// has reports whether the item has the mark already.
	has func(Item) bool
	set func(Item)
	// request is the Graph call that sets the mark.
	request func(s *session, item Item) batchRequest
	inverse *marking
	// chats is whether a chat can have the mark.
	chats bool
}

var markedRead, markedUnread, flagged, unflagged = markings()

func markings() (read, unread, flag, unflag *marking) {
	readMark := func(said string, value bool, chatAction string) *marking {
		return &marking{
			said: said,
			has: func(i Item) bool {
				if i.Kind == "chat" {
					return i.Chat.IsRead == value
				}
				return i.Email.IsRead == value
			},
			set: func(i Item) {
				if i.Kind == "chat" {
					i.Chat.IsRead = value
				} else {
					i.Email.IsRead = value
				}
			},
			request: func(s *session, i Item) batchRequest {
				if i.Kind == "chat" {
					return batchRequest{Method: "POST", URL: "/chats/" + i.Chat.ChatID + "/" + chatAction, Body: s.client.chatUser()}
				}
				return batchRequest{Method: "PATCH", URL: "/me/messages/" + s.messageID(i.Email), Body: map[string]bool{"isRead": value}}
			},
			chats: true,
		}
	}
	flagMark := func(said string, value bool, status string) *marking {
		return &marking{
			said: said,
			has:  func(i Item) bool { return i.Email.Flagged == value },
			set:  func(i Item) { i.Email.Flagged = value },
			request: func(s *session, i Item) batchRequest {
				return batchRequest{Method: "PATCH", URL: "/me/messages/" + s.messageID(i.Email), Body: map[string]any{"flag": map[string]string{"flagStatus": status}}}
			},
		}
	}
	read, unread = readMark("Marked as read", true, "markChatReadForUser"), readMark("Marked as unread", false, "markChatUnreadForUser")
	flag, unflag = flagMark("Flagged", true, "flagged"), flagMark("Unflagged", false, "notFlagged")
	read.inverse, unread.inverse = unread, read
	flag.inverse, unflag.inverse = unflag, flag
	return read, unread, flag, unflag
}

// selection is the items a verb works on. one and many name them after a
// count; a single item the user picked by number goes by its title instead.
type selection struct {
	items     []Item
	title     string
	one, many string
}

func (sel selection) describe(count int) string {
	switch {
	case sel.title != "":
		return sel.title
	case count == 1:
		return "1 " + sel.one
	}
	return fmt.Sprintf("%d %s", count, sel.many)
}

const selectionUsage = "N, or: sender N, subject N, focused, other, notices, lists, external"

// selectItems reads what a marking verb should work on: an item number, or a
// word for a group of the listed emails.
func (s *session) selectItems(args []string) (selection, error) {
	usage := fmt.Errorf("say which: %s", selectionUsage)
	emails := func(what string, match func(*Email) bool) selection {
		sel := selection{one: "email " + what, many: "emails " + what}
		for _, item := range s.items {
			if item.Kind == "email" && match(item.Email) {
				sel.items = append(sel.items, item)
			}
		}
		return sel
	}
	switch len(args) {
	case 1:
		switch args[0] {
		case "focused", "other":
			return emails("in "+strings.ToUpper(args[0][:1])+args[0][1:], func(e *Email) bool { return e.Classification == args[0] }), nil
		case "notices":
			sel := emails("", (*Email).isMeetingNotice)
			sel.one, sel.many = "meeting notice", "meeting notices"
			return sel, nil
		case "lists":
			return emails("from a mailing list", func(e *Email) bool { return e.MailingList }), nil
		case "external":
			_, own, _ := strings.Cut(s.client.userMail, "@")
			if own == "" {
				return selection{}, fmt.Errorf("Microsoft did not say what your own domain is")
			}
			return emails("from outside "+own, func(e *Email) bool {
				_, domain, ok := strings.Cut(e.FromAddress, "@")
				return ok && !strings.EqualFold(domain, own)
			}), nil
		case "sender", "subject":
			return selection{}, usage
		}
		item, err := s.item(args[0])
		if err != nil {
			return selection{}, err
		}
		return selection{items: []Item{item}, title: item.title()}, nil
	case 2:
		if args[0] != "sender" && args[0] != "subject" {
			return selection{}, usage
		}
		like, err := s.email(args[1])
		if err != nil {
			return selection{}, err
		}
		if args[0] == "sender" {
			return emails("from "+like.From, func(e *Email) bool { return strings.EqualFold(e.FromAddress, like.FromAddress) }), nil
		}
		subject := bareSubject(like.Subject)
		return emails("about "+subject, func(e *Email) bool { return strings.EqualFold(bareSubject(e.Subject), subject) }), nil
	}
	return selection{}, usage
}

// title is how a message to the user names one item.
func (i Item) title() string {
	if i.Kind == "chat" {
		return truncate(i.Chat.Topic, 50)
	}
	return truncate(i.Email.Subject, 50)
}

// mark handles done, unmark, flag and unflag.
func (s *session) mark(m *marking, args []string) (string, error) {
	sel, err := s.selectItems(args)
	if err != nil {
		return "", err
	}
	if sel.title != "" {
		if sel.items[0].Kind == "chat" && !m.chats {
			return "", fmt.Errorf("item %s is a chat, and this works on emails", args[0])
		}
		return s.apply(m, sel)
	}
	var without []Item
	for _, item := range sel.items {
		if !m.has(item) {
			without = append(without, item)
		}
	}
	sel.items = without
	if len(without) == 0 {
		return fmt.Sprintf("Nothing to change: no %s in the list needs it.", sel.one), nil
	}
	return s.apply(m, sel)
}

// apply gives the mark to every item of the selection. What worked stays when
// some of it fails, can be undone, and is said in the error.
func (s *session) apply(m *marking, sel selection) (string, error) {
	done, failed, err := s.send(m, sel.items)
	what := sel.describe(len(done))
	if len(done) > 0 {
		left := done
		s.canUndo(lowerFirst(m.said)+", "+what, func() error {
			var err error
			_, left, err = s.send(m.inverse, left)
			return err
		})
	}
	switch {
	case err == nil:
		return m.said + ": " + what, nil
	case len(done) == 0:
		return "", err
	}
	return "", fmt.Errorf("%s: %s; %d failed: %w", lowerFirst(m.said), what, len(failed), err)
}

// send asks Graph for the mark on each item, and answers which got it, which
// did not and the first reason why.
func (s *session) send(m *marking, items []Item) (done, failed []Item, err error) {
	requests := make([]batchRequest, len(items))
	for i, item := range items {
		requests[i] = m.request(s, item)
	}
	for i, e := range s.client.sendAll(requests) {
		if e != nil {
			failed = append(failed, items[i])
			if err == nil {
				err = e
			}
			continue
		}
		m.set(items[i])
		done = append(done, items[i])
	}
	return done, failed, err
}

// restore handles `restore mail today` and `restore chat today`, which mark
// unread again what came in today and has been read.
func (s *session) restore(args []string) (string, error) {
	if len(args) != 2 || args[1] != "today" || (args[0] != "mail" && args[0] != "chat") {
		return "", fmt.Errorf("usage: restore mail today, or restore chat today")
	}
	sel := selection{one: "email from today", many: "emails from today"}
	if args[0] == "mail" {
		emails, err := s.client.ReadEmailsSince(windowStart(0))
		if err != nil {
			return "", err
		}
		for i := range emails {
			sel.items = append(sel.items, Item{Kind: "email", Email: &emails[i]})
		}
	} else {
		sel.one, sel.many = "chat from today", "chats from today"
		if !s.cfg.EnableTeams {
			return "", fmt.Errorf("Teams is disabled in your config")
		}
		chats, err := s.client.ChatsSince(windowStart(0))
		if err != nil {
			return "", err
		}
		for i := range chats {
			if chats[i].IsRead && !chats[i].Mine {
				sel.items = append(sel.items, Item{Kind: "chat", Chat: &chats[i]})
			}
		}
	}
	if len(sel.items) == 0 {
		return fmt.Sprintf("Nothing to change: no %s has been read.", sel.one), nil
	}
	s.reload = true
	return s.apply(markedUnread, sel)
}

// bareSubject is a subject without the prefixes replies and forwards add.
func bareSubject(subject string) string {
	for {
		subject = strings.TrimSpace(subject)
		prefix, rest, ok := strings.Cut(subject, ":")
		if !ok {
			return subject
		}
		switch strings.ToLower(prefix) {
		case "re", "fw", "fwd", "aw", "wg":
			subject = rest
		default:
			return subject
		}
	}
}

func lowerFirst(s string) string {
	return strings.ToLower(s[:1]) + s[1:]
}
