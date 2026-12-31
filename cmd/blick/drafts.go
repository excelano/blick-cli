// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const draftsUsage = "drafts [list | resume <id> | delete <id>]"

// draft is a message whose send failed, as it is kept on disk: a few header
// lines, a blank line, and the body.
type draft struct {
	ID          string
	To, Cc, Bcc []string
	// Attach holds the attachments' paths, not their contents.
	Attach  []string
	Subject string
	Body    string
}

func draftsDir() string { return filepath.Join(configDir(), "drafts") }

func draftID(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".eml")
}

// draftPath is the file a draft's id names. An id is a bare name, so one that
// would lead out of the drafts folder names no draft.
func draftPath(id string) (string, error) {
	if id == "" || id != filepath.Base(id) || strings.HasPrefix(id, ".") {
		return "", fmt.Errorf("no draft %q", id)
	}
	path := filepath.Join(draftsDir(), id+".eml")
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("no draft %q", id)
	}
	return path, nil
}

// saveDraftCopy keeps an unsent message under a timestamped name so a
// transient Graph failure doesn't lose work. Returns the path written.
func saveDraftCopy(d draft) (string, error) {
	if err := os.MkdirAll(draftsDir(), 0700); err != nil {
		return "", err
	}

	var h strings.Builder
	fmt.Fprintf(&h, "To: %s\n", strings.Join(d.To, ", "))
	if len(d.Cc) > 0 {
		fmt.Fprintf(&h, "Cc: %s\n", strings.Join(d.Cc, ", "))
	}
	if len(d.Bcc) > 0 {
		fmt.Fprintf(&h, "Bcc: %s\n", strings.Join(d.Bcc, ", "))
	}
	for _, path := range d.Attach {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		fmt.Fprintf(&h, "Attach: %s\n", path)
	}
	fmt.Fprintf(&h, "Subject: %s\n\n%s\n", d.Subject, d.Body)

	stamp := time.Now().Format("20060102-150405")
	for n := 1; ; n++ {
		name := stamp
		if n > 1 {
			name = fmt.Sprintf("%s-%d", stamp, n)
		}
		path := filepath.Join(draftsDir(), name+".eml")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.WriteString(h.String())
		return path, errors.Join(err, f.Close())
	}
}

func readDraft(path string) (draft, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return draft{}, err
	}
	d := draft{ID: draftID(path)}
	head, body, _ := strings.Cut(string(data), "\n\n")
	d.Body = strings.TrimRight(body, "\n")
	for _, line := range strings.Split(head, "\n") {
		name, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch name {
		case "To":
			d.To = splitRecipients([]string{value})
		case "Cc":
			d.Cc = splitRecipients([]string{value})
		case "Bcc":
			d.Bcc = splitRecipients([]string{value})
		case "Attach":
			d.Attach = append(d.Attach, value)
		case "Subject":
			d.Subject = value
		}
	}
	return d, nil
}

// savedDrafts reads every saved draft, oldest first.
func savedDrafts() ([]draft, error) {
	paths, err := filepath.Glob(filepath.Join(draftsDir(), "*.eml"))
	if err != nil {
		return nil, err
	}
	drafts := make([]draft, 0, len(paths))
	for _, path := range paths {
		d, err := readDraft(path)
		if err != nil {
			return nil, err
		}
		drafts = append(drafts, d)
	}
	return drafts, nil
}

// needsGraphForDrafts reports whether a drafts command sends mail, and so has
// to sign in.
func needsGraphForDrafts(args []string) bool {
	return len(args) > 0 && args[0] == "resume"
}

func runDrafts(client *GraphClient, args []string) {
	if err := draftsCommand(client, args, newShellComposeReader()); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func replDrafts(client *GraphClient, args []string) {
	if err := draftsCommand(client, args, replComposeReader{}); err != nil {
		fmt.Printf("  %sError: %v%s\n", red, err, reset)
	}
}

func draftsCommand(client *GraphClient, args []string, reader composeReader) error {
	if len(args) == 0 || (len(args) == 1 && args[0] == "list") {
		return listDrafts()
	}
	if len(args) != 2 || (args[0] != "resume" && args[0] != "delete") {
		return fmt.Errorf("usage: %s", draftsUsage)
	}
	path, err := draftPath(args[1])
	if err != nil {
		return err
	}
	if args[0] == "delete" {
		if err := os.Remove(path); err != nil {
			return err
		}
		fmt.Printf("  Deleted draft %s\n", args[1])
		return nil
	}
	d, err := readDraft(path)
	if err != nil {
		return err
	}
	return composeAndSend(client, composeArgs{
		Recipients: d.To, Cc: d.Cc, Bcc: d.Bcc, Attach: d.Attach,
		Subject: d.Subject, Body: d.Body, Draft: path,
	}, reader)
}

func listDrafts() error {
	drafts, err := savedDrafts()
	if err != nil {
		return err
	}
	if len(drafts) == 0 {
		fmt.Printf("  %sNo saved drafts%s\n", dim, reset)
		return nil
	}
	for _, d := range drafts {
		fmt.Printf("  %s%s%s  %s — %q\n", cyan, d.ID, reset, strings.Join(d.To, ", "), truncate(d.Subject, 50))
	}
	return nil
}

// removeResumed deletes the file a message was resumed from once it is sent,
// or saved again under another name.
func removeResumed(path, savedAs string) {
	if path != "" && path != savedAs {
		_ = os.Remove(path)
	}
}
