package session

import (
	"fmt"
	"strings"
)

// Theme is the palette choice: the one the system implies, or one of the
// two named. It is what config.json stores as "theme"; the empty string
// is System, so a config written before the field existed follows the
// system. What a theme looks like is each front end's business.
type Theme string

const (
	ThemeSystem Theme = ""
	ThemeLinen  Theme = "linen"
	ThemeOnyx   Theme = "onyx"
)

// ParseTheme reads the --theme flag's spelling (and config.json's).
func ParseTheme(s string) (Theme, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "system", "auto":
		return ThemeSystem, nil
	case "linen", "light":
		return ThemeLinen, nil
	case "onyx", "dark":
		return ThemeOnyx, nil
	}
	return ThemeSystem, fmt.Errorf("theme %q: want system, linen or onyx", s)
}

// String is the word a menu would show.
func (t Theme) String() string {
	switch t {
	case ThemeLinen:
		return "Linen"
	case ThemeOnyx:
		return "Onyx"
	}
	return "System"
}

// LogTab is one of the log's two views: this program's own log, or the
// iPod's (CORELOG.BIN).
type LogTab int

// The tabs, in the order they are drawn.
const (
	LogTabWindow LogTab = iota
	LogTabIPod
)

// String names the tab as it is drawn.
func (t LogTab) String() string {
	if t == LogTabIPod {
		return "The iPod"
	}
	return "This window"
}
