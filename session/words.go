package session

import (
	"regexp"
	"strings"
	"time"

	"github.com/BrandonDedolph/core-lib/flasher"
)

// SourceName is the last element of the music folder, for a line that has
// room for a word and not for a path.
func SourceName(src string) string {
	src = strings.TrimRight(strings.TrimSpace(src), `\/`)
	if src == "" {
		return "your music folder"
	}
	if i := strings.LastIndexAny(src, `\/`); i >= 0 && i+1 < len(src) {
		return src[i+1:]
	}
	return src
}

// FileBase is the last element of a path written on either OS, for a button
// that has room for a file name and not for where it lives.
func FileBase(p string) string {
	p = strings.TrimRight(p, `\/`)
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// Tail keeps the last n lines of a block, which is what a dialog has
// room for.
func Tail(s string, n int) string {
	s = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return "…\n" + strings.Join(lines[len(lines)-n:], "\n")
}

// AppleBackupName is the file that promise is about: the name the flasher
// will give Apple's firmware for this serial today. The log carries it (see
// startRefresh); the screen says it in words.
func AppleBackupName(serial string) string {
	return flasher.AppleBackupFileName(serial, time.Now())
}

// ModelWords is the model as the Hardware row says it: "iPod Video 5.5G,
// 80 GB".
func ModelWords(m string) string {
	m = strings.TrimSpace(m)
	if m == "" {
		return DefaultDeviceName
	}
	if g := modelRE.FindStringSubmatch(m); g != nil {
		return g[1] + ", " + g[2]
	}
	return m
}

// modelRE splits "iPod Video 5.5G 80 GB" into the model and its size.
var modelRE = regexp.MustCompile(`^(.*\S) (\d+ ?[GT]B)$`)
