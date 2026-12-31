// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"fmt"
	"strconv"
	"strings"
)

// session is what blick's prompt works on: the numbered items last listed and
// the changes that can be undone.
type session struct {
	client *GraphClient
	cfg    Config
	items  []Item
	// meetings are today's as last listed, numbered m1, m2 and on; nil before.
	meetings []Meeting
	undos    []undoEntry
	// moved has the new ID of each message moved, under the one it retired,
	// so an undo that began before a refresh still finds its message.
	moved map[string]string
	// reload asks the prompt to refresh the dashboard after this verb.
	reload bool
}

// undoEntry reverses one change. An entry whose revert fails stays, and takes
// up what is left when it is tried again.
type undoEntry struct {
	what   string
	revert func() error
}

// run carries out a verb that works on the session's items. It answers what to
// tell the user, and false for a verb that is not one of them.
func (s *session) run(fields []string) (string, error, bool) {
	var message string
	var err error
	switch args := fields[1:]; fields[0] {
	case "done":
		message, err = s.mark(markedRead, args)
	case "unmark":
		message, err = s.mark(markedUnread, args)
	case "flag":
		message, err = s.mark(flagged, args)
	case "unflag":
		message, err = s.mark(unflagged, args)
	case "restore":
		message, err = s.restore(args)
	case "delete":
		message, err = s.deleteItem(args)
	case "move":
		message, err = s.moveItem(args)
	case "thread":
		message, err = s.thread(args)
	case "copy":
		message, err = s.copyItem(args)
	case "today", "t":
		message, err = s.today(args)
	case "conflicts":
		message, err = s.conflicts(args)
	case "accept", "tentative", "decline":
		message, err = s.answer(fields[0], args)
	case "late":
		message, err = s.late(args)
	case "undo":
		message, err = s.undo(args)
	default:
		return "", nil, false
	}
	return message, err, true
}

// item answers the listed item a user named by its number.
func (s *session) item(number string) (Item, error) {
	n, err := strconv.Atoi(number)
	if err != nil {
		return Item{}, fmt.Errorf("not an item number: %q", number)
	}
	if n < 1 || n > len(s.items) {
		return Item{}, fmt.Errorf("no item %d in the list", n)
	}
	return s.items[n-1], nil
}

// email answers the listed email a user named by its number.
func (s *session) email(number string) (*Email, error) {
	item, err := s.item(number)
	if err != nil {
		return nil, err
	}
	if item.Kind != "email" {
		return nil, fmt.Errorf("item %s is a chat, and this works on emails", number)
	}
	return item.Email, nil
}

func (s *session) undo(args []string) (string, error) {
	if len(args) > 0 {
		return "", fmt.Errorf("usage: undo")
	}
	if len(s.undos) == 0 {
		return "Nothing to undo.", nil
	}
	last := s.undos[len(s.undos)-1]
	if err := last.revert(); err != nil {
		return "", fmt.Errorf("could not undo it all, and undo tries the rest again: %w", err)
	}
	s.undos = s.undos[:len(s.undos)-1]
	return "Undone: " + last.what, nil
}

func (s *session) canUndo(what string, revert func() error) {
	s.undos = append(s.undos, undoEntry{what, revert})
}

// messageID is the ID a message goes by now.
func (s *session) messageID(e *Email) string {
	id := e.ID
	for {
		next, ok := s.moved[id]
		if !ok {
			return id
		}
		id = next
	}
}

// copyItem handles `copy sender N` and `copy chat N`.
func (s *session) copyItem(args []string) (string, error) {
	if len(args) != 2 || (args[0] != "sender" && args[0] != "chat") {
		return "", fmt.Errorf("usage: copy sender N, or copy chat N")
	}
	item, err := s.item(args[1])
	if err != nil {
		return "", err
	}
	var text string
	switch {
	case args[0] == "sender" && item.Kind == "email":
		text = item.Email.FromAddress
	case args[0] == "chat" && item.Kind == "chat":
		text = item.Chat.WebURL
	default:
		return "", fmt.Errorf("item %s is %s", args[1], map[string]string{"email": "an email", "chat": "a chat"}[item.Kind])
	}
	if text == "" {
		return "", fmt.Errorf("Microsoft gave nothing to copy for item %s", args[1])
	}
	if err := copyText(text); err != nil {
		return "", fmt.Errorf("could not copy %s: %w", text, err)
	}
	return "Copied: " + strings.TrimSpace(text), nil
}
