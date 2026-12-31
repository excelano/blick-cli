// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// copyText puts text on the system clipboard.
var copyText = systemCopy

func systemCopy(text string) error {
	var tools [][]string
	switch runtime.GOOS {
	case "windows":
		tools = [][]string{{"clip"}}
	case "darwin":
		tools = [][]string{{"pbcopy"}}
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			tools = append(tools, []string{"wl-copy"})
		}
		tools = append(tools, []string{"xclip", "-selection", "clipboard"})
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool[0]); err != nil {
			continue
		}
		cmd := exec.Command(tool[0], tool[1:]...)
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	return fmt.Errorf("no clipboard tool found; install wl-clipboard on Wayland or xclip on X11")
}
