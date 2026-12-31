// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"fmt"
	"strings"
	"time"
)

// presenceHold is how long a presence set without a duration holds before
// Graph reverts it: long enough to cover a workday, short enough that a
// forgotten "dnd" clears itself by evening. Graph takes a session of 5 minutes
// to 4 hours, so sessionHoldMax caps the session behind a longer one.
const (
	presenceHold   = 8 * time.Hour
	holdMin        = 5 * time.Minute
	holdMax        = 24 * time.Hour
	sessionHoldMax = 4 * time.Hour
)

// presenceOption maps a blick presence keyword to the Graph availability +
// activity pair it writes. Order here is the order shown in usage and errors.
type presenceOption struct {
	key          string
	availability string
	activity     string
}

var presenceOptions = []presenceOption{
	{"available", "Available", "Available"},
	{"busy", "Busy", "Busy"},
	{"dnd", "DoNotDisturb", "DoNotDisturb"},
	{"brb", "BeRightBack", "BeRightBack"},
	{"away", "Away", "Away"},
	{"offline", "Offline", "OffWork"},
}

func lookupPresence(key string) (presenceOption, bool) {
	for _, o := range presenceOptions {
		if o.key == key {
			return o, true
		}
	}
	return presenceOption{}, false
}

// presenceKeys is the "available | busy | ..." list for usage messages.
func presenceKeys() string {
	keys := make([]string, len(presenceOptions))
	for i, o := range presenceOptions {
		keys[i] = o.key
	}
	return strings.Join(keys, " | ")
}

// presenceColor maps an availability to the dashboard status-dot color. The
// text label always carries the meaning; the color is a secondary cue (and
// non-color-safe, so it never stands alone).
func presenceColor(availability string) string {
	switch availability {
	case "Available", "AvailableIdle":
		return green
	case "Busy", "BusyIdle", "DoNotDisturb":
		return red
	case "Away", "BeRightBack":
		return yellow
	default: // Offline, PresenceUnknown, and anything unexpected
		return dim
	}
}

// presenceLabel renders a read presence for display, appending the activity
// only when it adds information beyond the availability.
func presenceLabel(p presenceState) string {
	if p.Activity != "" && p.Activity != p.Availability {
		return fmt.Sprintf("%s (%s)", p.Availability, p.Activity)
	}
	if p.Availability == "" {
		return "unknown"
	}
	return p.Availability
}

// parseHold reads how long a presence should hold, as in 30m, 1h or 1h30m.
func parseHold(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil || d < holdMin || d > holdMax {
		return 0, fmt.Errorf("not a duration from 5m to 24h: %q (try 30m or 1h30m)", s)
	}
	return d.Round(time.Minute), nil
}

// iso8601 is a duration in whole minutes the way Graph takes one.
func iso8601(d time.Duration) string {
	return fmt.Sprintf("PT%dM", int(d.Minutes()))
}

// permissionHint adds to a 403 how to grant the permission it is missing. A
// token from before blick asked for a permission does not gain it on refresh.
func permissionHint(err error, permission string) error {
	if err == nil || !strings.Contains(err.Error(), "returned 403") {
		return err
	}
	return fmt.Errorf("%w\nThis usually means your sign-in lacks the %s permission. Run `blick logout`, then blick again to grant it", err, permission)
}

// setPresence applies `<state> [duration]` and answers what to tell the user.
// The preferred presence is the lasting override the Teams status picker
// writes, and shows only while a session exists, so every state but offline
// also registers one. A session that fails is a note rather than an error: the
// status still shows wherever a Teams client is signed in.
func setPresence(client *GraphClient, args []string) (string, error) {
	if len(args) == 0 || len(args) > 2 {
		return "", fmt.Errorf("usage: presence [%s] [30m]", presenceKeys())
	}
	opt, ok := lookupPresence(strings.ToLower(args[0]))
	if !ok {
		return "", fmt.Errorf("unknown presence %q; choose one of: %s", args[0], presenceKeys())
	}
	hold, message := presenceHold, fmt.Sprintf("Presence set to %s.", opt.key)
	if len(args) == 2 {
		var err error
		if hold, err = parseHold(args[1]); err != nil {
			return "", err
		}
		message = fmt.Sprintf("Presence set to %s for %s.", opt.key, formatDuration(hold))
	}
	if err := client.setUserPreferredPresence(opt.availability, opt.activity, iso8601(hold)); err != nil {
		return "", permissionHint(err, "Presence.ReadWrite")
	}
	if opt.availability != "Offline" {
		session := iso8601(min(hold, sessionHoldMax))
		if err := client.setPresenceSession(client.clientID, opt.availability, opt.activity, session); err != nil {
			message += fmt.Sprintf(" It may not show unless a Teams client is signed in: %v", err)
		}
	}
	return message, nil
}

// runPresence handles `presence [state] [duration]`, which reports the current
// presence when given nothing.
func runPresence(client *GraphClient, args []string) (string, error) {
	if len(args) > 0 {
		return setPresence(client, args)
	}
	p, err := client.getPresence()
	if err != nil {
		return "", permissionHint(err, "Presence.ReadWrite")
	}
	return "Presence: " + presenceLabel(p), nil
}

// runStatus handles `status`, `status set <message>` and `status clear`, the
// Teams status message.
func runStatus(client *GraphClient, args []string) (string, error) {
	switch {
	case len(args) == 0:
		p, err := client.getPresence()
		if err != nil {
			return "", permissionHint(err, "Presence.ReadWrite")
		}
		if p.statusMessage() == "" {
			return "No status message is set.", nil
		}
		return "Status message: " + p.statusMessage(), nil
	case len(args) == 1 && args[0] == "clear":
		return "Status message cleared.", permissionHint(client.setStatusMessage(""), "Presence.ReadWrite")
	case args[0] == "set":
		if text := unquote(strings.Join(args[1:], " ")); text != "" {
			return "Status message set: " + text, permissionHint(client.setStatusMessage(text), "Presence.ReadWrite")
		}
	}
	return "", fmt.Errorf("usage: status [set <message> | clear]")
}

// unquote takes off the quotes a user puts around a phrase at blick's own
// prompt, which has no shell to do it.
func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}
