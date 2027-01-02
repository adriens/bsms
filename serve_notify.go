package main

import (
	"encoding/base64"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// termNotification is the escape sequence that shows n as a desktop
// notification in the terminal described by getenv, as the console does:
// OSC 99 for kitty, OSC 777 for Ghostty, WezTerm, foot, VTE and Windows
// Terminal, OSC 9 for iTerm2; "" for any other terminal, which would print it.
func termNotification(n tea.Notification, getenv func(string) string) string {
	term, prog := strings.ToLower(getenv("TERM")), strings.ToLower(getenv("TERM_PROGRAM"))
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r == ';':
				return ','
			case r < ' ' || r == 0x7f:
				return ' '
			}
			return r
		}, s)
	}
	var seq string
	switch {
	case getenv("KITTY_WINDOW_ID") != "" || strings.Contains(term, "kitty"):
		b64 := base64.StdEncoding.EncodeToString
		meta := []string{"i=bsms", "e=1", "d=0"}
		if n.Urgency == tea.UrgencyHigh {
			meta = append(meta, "u=2")
		}
		seq = ansi.DesktopNotification(b64([]byte(n.Title)), meta...) +
			ansi.DesktopNotification(b64([]byte(n.Body)), "i=bsms", "e=1", "p=body")
	case prog == "ghostty" || strings.Contains(term, "ghostty") || getenv("GHOSTTY_RESOURCES_DIR") != "",
		prog == "wezterm" || getenv("WEZTERM_EXECUTABLE") != "",
		strings.HasPrefix(term, "foot"), getenv("VTE_VERSION") != "", getenv("WT_SESSION") != "":
		seq = ansi.URxvtExt("notify", clean(n.Title), clean(n.Body))
	case prog == "iterm.app" || strings.ToLower(getenv("LC_TERMINAL")) == "iterm2":
		seq = ansi.Notify(clean(n.Title + ": " + n.Body))
	default:
		return ""
	}
	if getenv("TMUX") != "" {
		seq = ansi.TmuxPassthrough(seq)
	}
	return seq
}
