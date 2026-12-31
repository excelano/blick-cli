// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"encoding/json"
	"fmt"
)

// defaultReply is what automatic replies say when Outlook holds no text for
// them yet.
const defaultReply = "I'm out of the office and will reply when I return."

const oooPermission = "MailboxSettings.ReadWrite"

type automaticReplies struct {
	Status           string `json:"status"`
	ExternalAudience string `json:"externalAudience,omitempty"`
	Internal         string `json:"internalReplyMessage,omitempty"`
	External         string `json:"externalReplyMessage,omitempty"`
}

func (g *GraphClient) automaticReplies() (automaticReplies, error) {
	var r automaticReplies
	data, err := g.get("/me/mailboxSettings/automaticRepliesSetting", nil)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(data, &r)
}

func (g *GraphClient) setAutomaticReplies(r automaticReplies) error {
	return g.patch("/me/mailboxSettings", map[string]any{"automaticRepliesSetting": r})
}

// runOOO handles `ooo`, `ooo on` and `ooo off`, Outlook's automatic replies.
// The reply text Outlook holds is kept across both.
func runOOO(client *GraphClient, cfg Config, args []string) (string, error) {
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	if len(args) > 1 || (verb != "" && verb != "on" && verb != "off") {
		return "", fmt.Errorf("usage: ooo [on | off]")
	}
	if !cfg.EnableOOO {
		return "", fmt.Errorf("automatic replies need one more permission, %s. Set \"enable_ooo\": true in config.json, run `blick logout`, then blick again to grant it", oooPermission)
	}
	if verb == "off" {
		return "Automatic replies are off.", permissionHint(client.setAutomaticReplies(automaticReplies{Status: "disabled"}), oooPermission)
	}

	replies, err := client.automaticReplies()
	if err != nil {
		return "", permissionHint(err, oooPermission)
	}
	if verb == "on" {
		replies.Status = "alwaysEnabled"
		if replies.Internal == "" {
			replies.Internal = defaultReply
		}
		if replies.External == "" {
			replies.External = defaultReply
		}
		if err := client.setAutomaticReplies(replies); err != nil {
			return "", permissionHint(err, oooPermission)
		}
	}
	switch replies.Status {
	case "disabled":
		return "Automatic replies are off.", nil
	case "scheduled":
		return "Automatic replies are scheduled: " + flatten(flattenHTML(replies.Internal), " "), nil
	}
	return "Automatic replies are on: " + flatten(flattenHTML(replies.Internal), " "), nil
}
