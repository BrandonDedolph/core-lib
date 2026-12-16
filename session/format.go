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

// ProseSize is a size inside a sentence: ONE number, in the unit a person
// reads a download in.
//
// disk.HumanSize is the right thing on a facts row, where both the decimal
// and the binary number are wanted and the row is a row. In the middle of a
// sentence it produces "306800000 B (292.6 MiB)" — a parenthesis inside a
// parenthesis, and a raw byte count nobody reads — so this line rounds once
// and says it once.
func ProseSize(n int64) string {
	switch f := float64(n); {
	case n <= 0:
		return "0 B"
	case n < 1e6:
		return fmt.Sprintf("%.0f kB", f/1e3)
	case n < 1e9:
		return fmt.Sprintf("%.0f MB", f/1e6)
	default:
		return fmt.Sprintf("%.1f GB", f/1e9)
	}
}
