// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// mailFolder is a folder a message can be moved to. id is a folder ID or one
// of the names Graph knows a standard folder by.
type mailFolder struct {
	id   string
	path string // "Projects/Q3 Audit" for a folder inside another
}

// standardFolders are the folders every mailbox has, under the names people
// type for them. They match only where no folder of the mailbox does, since a
// mailbox in another language calls them something else.
var standardFolders = map[string]mailFolder{
	"inbox":         {"inbox", "Inbox"},
	"archive":       {"archive", "Archive"},
	"deleted":       {"deleteditems", "Deleted Items"},
	"deleted items": {"deleteditems", "Deleted Items"},
	"junk":          {"junkemail", "Junk Email"},
	"junk email":    {"junkemail", "Junk Email"},
}

// mailFolders lists the mailbox's folders and those directly inside them, read
// once for the life of the client.
func (g *GraphClient) mailFolders() ([]mailFolder, error) {
	if g.folders != nil {
		return g.folders, nil
	}
	data, err := g.get("/me/mailFolders", url.Values{
		"$top":    {"100"},
		"$select": {"id,displayName"},
		"$expand": {"childFolders($select=id,displayName;$top=100)"},
	})
	if err != nil {
		return nil, err
	}
	type folder struct {
		ID           string   `json:"id"`
		DisplayName  string   `json:"displayName"`
		ChildFolders []folder `json:"childFolders"`
	}
	var result struct {
		Value []folder `json:"value"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	folders := []mailFolder{}
	for _, f := range result.Value {
		folders = append(folders, mailFolder{f.ID, f.DisplayName})
		for _, c := range f.ChildFolders {
			folders = append(folders, mailFolder{c.ID, f.DisplayName + "/" + c.DisplayName})
		}
	}
	g.folders = folders
	return folders, nil
}

// findFolder answers the folder a user named, by its own name or as
// Parent/Child, whatever the case.
func (g *GraphClient) findFolder(name string) (mailFolder, error) {
	folders, err := g.mailFolders()
	if err != nil {
		return mailFolder{}, err
	}
	var named []mailFolder
	for _, f := range folders {
		if strings.EqualFold(f.path, name) {
			return f, nil
		}
		if strings.EqualFold(f.path[strings.LastIndex(f.path, "/")+1:], name) {
			named = append(named, f)
		}
	}
	switch len(named) {
	case 0:
		if f, ok := standardFolders[strings.ToLower(name)]; ok {
			return f, nil
		}
		return mailFolder{}, fmt.Errorf("no folder is called %q", name)
	case 1:
		return named[0], nil
	}
	paths := make([]string, len(named))
	for i, f := range named {
		paths[i] = f.path
	}
	return mailFolder{}, fmt.Errorf("more than one folder is called %q: %s", name, strings.Join(paths, ", "))
}

// MoveEmail moves a message and answers the ID it has from then on and the ID
// of the folder it is in.
func (g *GraphClient) MoveEmail(id, folderID string) (newID, parentID string, err error) {
	data, err := g.post("/me/messages/"+id+"/move", map[string]string{"destinationId": folderID})
	if err != nil {
		return "", "", err
	}
	var moved struct {
		ID             string `json:"id"`
		ParentFolderID string `json:"parentFolderId"`
	}
	if err := json.Unmarshal(data, &moved); err != nil {
		return "", "", err
	}
	if moved.ID == "" {
		return "", "", fmt.Errorf("the message moved, but Microsoft did not say where to")
	}
	return moved.ID, moved.ParentFolderID, nil
}

func (s *session) deleteItem(args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("usage: delete N")
	}
	return s.move(args[0], func() (mailFolder, error) { return standardFolders["deleted"], nil })
}

func (s *session) moveItem(args []string) (string, error) {
	if len(args) < 2 {
		return "", fmt.Errorf("usage: move N <folder>")
	}
	return s.move(args[0], func() (mailFolder, error) { return s.client.findFolder(unquote(strings.Join(args[1:], " "))) })
}

func (s *session) move(number string, find func() (mailFolder, error)) (string, error) {
	email, err := s.email(number)
	if err != nil {
		return "", err
	}
	to, err := find()
	if err != nil {
		return "", err
	}
	from := email.FolderID
	if err := s.relocate(email, to.id); err != nil {
		return "", err
	}
	title := truncate(email.Subject, 50)
	s.canUndo("moved to "+to.path+", "+title, func() error { return s.relocate(email, from) })
	return fmt.Sprintf("Moved to %s: %s", to.path, title), nil
}

// relocate moves a message and brings its row up to date. Should the Junk
// Email folder not be known, the row counts as junk, which keeps its links and
// attachments shut.
func (s *session) relocate(email *Email, folderID string) error {
	old := s.messageID(email)
	id, parent, err := s.client.MoveEmail(old, folderID)
	if err != nil {
		return err
	}
	if s.moved == nil {
		s.moved = map[string]string{}
	}
	if id != old {
		s.moved[old] = id
	}
	delete(s.moved, id)
	email.ID, email.FolderID = id, parent
	junk, err := s.client.junkFolderID()
	email.Junk = err != nil || parent == junk
	return nil
}
