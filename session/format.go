package session

import (
	"fmt"
	"strings"
)

// Words and numbers every front end shows the same way.

// humanBinary is a byte count in 1024-based units with the names Windows
// gives them (GB, MB, KB), one decimal for GB.
func HumanBinary(n int64) (string, string) {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f", float64(n)/(1<<30)), "GB"
	case n >= 1<<20:
		return fmt.Sprintf("%.0f", float64(n)/(1<<20)), "MB"
	default:
		return fmt.Sprintf("%.0f", float64(n)/(1<<10)), "KB"
	}
}

// installedTag is the "v0.1.2" out of fwpart.VersionText's
// "v0.1.2 (build …)", or "" when the text does not start with a tag.
func InstalledTag(firmware string) string {
	tag, _, _ := strings.Cut(strings.TrimSpace(firmware), " ")
	if strings.HasPrefix(tag, "v") {
		return tag
	}
	return ""
}

// Plural is "s" unless n is 1.
func Plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
