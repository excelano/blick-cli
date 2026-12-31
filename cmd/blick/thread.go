// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// threadMax is how many messages of one conversation are read.
const threadMax = 500

// Conversation returns the messages of a conversation from every folder,
// newest first. Graph does not sort a list filtered by conversation.
func (g *GraphClient) Conversation(id string) ([]Email, error) {
	var all []Email
	for len(all) < threadMax {
		data, err := g.get("/me/messages", url.Values{
			"$filter": {"conversationId eq '" + strings.ReplaceAll(id, "'", "''") + "'"},
			"$top":    {strconv.Itoa(unreadPage)},
			"$skip":   {strconv.Itoa(len(all))},
			"$select": {"id,from,receivedDateTime,bodyPreview"},
		})
		if err != nil {
			return nil, err
		}
		page, err := parseEmails(data, "")
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < unreadPage {
			break
		}
	}
	slices.SortStableFunc(all, func(a, b Email) int { return b.Received.Compare(a.Received) })
	return all, nil
}

func (s *session) thread(args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("usage: thread N")
	}
	email, err := s.email(args[0])
	if err != nil {
		return "", err
	}
	messages, err := s.client.Conversation(email.ConversationID)
	if err != nil {
		return "", err
	}
	noun := "messages"
	if len(messages) == 1 {
		noun = "message"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%s%s%s — %d %s, newest first\n", bold, email.Subject, reset, len(messages), noun)
	for _, m := range messages {
		fmt.Fprintf(&out, "\n%s%s%s  %s%s%s\n", bold, m.From, reset, dim, m.Received.Local().Format("Mon Jan 2 2006 3:04 PM"), reset)
		fmt.Fprintf(&out, "  %s\n", flatten(m.Preview, " "))
	}
	return out.String(), nil
}
