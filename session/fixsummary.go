package session

import (
	"fmt"
	"strings"

	"github.com/BrandonDedolph/core-lib/librarian"
)

// What Fix all is about to do, in words: the confirmation and the Fix tab
// both say it.

var countWords = [...]string{"No", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight",
	"Nine", "Ten", "Eleven", "Twelve"}

// costNothing is the cost line when a fix changes nothing a sync copies.
const costNothing = "Nothing here changes what the next sync copies."

// Choices is what Fix is handed: the two tick boxes and every album decision
// that is not a skip. A skip is dropped rather than sent, because
// librarian.Fix counts an album with no entry as skipped anyway and a map full
// of skips is a map that says nothing.
func (s *State) Choices() librarian.Choices {
	ch := librarian.Choices{
		FixNames:    s.FixNames,
		Organize:    s.Organize,
		DiscFolders: s.DiscFolders,
		// One Undo takes back this Fix and everything before it in the
		// session — the covers written by a click included.
		After: s.Journal,
	}
	for k, d := range s.ArtChoices {
		if d.Skip {
			continue
		}
		if _, low := s.Report.LowRes(k); low && !s.FixLowRes {
			continue // the row is unticked
		}
		if ch.Art == nil {
			ch.Art = map[librarian.AlbumKey]librarian.Decision{}
		}
		ch.Art[k] = d
	}
	return ch
}

// FixSummary is the sentence the Fix all confirmation leads with: what is
// about to happen to the files, and what it will cost on the next sync.
func (s *State) FixSummary() string {
	rep := s.Report
	if rep == nil {
		return ""
	}
	ch := s.Choices()
	var parts []string
	if n := CatNames.Count(rep); ch.FixNames && n > 0 {
		parts = append(parts, fmt.Sprintf("%s track%s renamed from their tags", CountWord(n), Plural(n)))
	}
	if n := CatFolders.Count(rep); ch.Organize && n > 0 {
		parts = append(parts, fmt.Sprintf("%s track%s moved into \"Album - Artist\" folders"+
			" (their album's art and playlist follow them)", CountWord(n), Plural(n)))
	}
	if n := CatDiscs.Count(rep); n > 0 && ch.DiscFolders {
		parts = append(parts, fmt.Sprintf("%s track%s split into Disc N folders", CountWord(n), Plural(n)))
	}
	added, replaced := 0, 0
	for key := range ch.Art {
		if _, low := rep.LowRes(key); low {
			replaced++
		} else {
			added++
		}
	}
	if added > 0 {
		parts = append(parts, fmt.Sprintf("%s cover%s downloaded and written into the FLACs", CountWord(added), Plural(added)))
	}
	if replaced > 0 {
		parts = append(parts, fmt.Sprintf("%s small cover%s replaced with larger ones (Undo puts them back)", CountWord(replaced), Plural(replaced)))
	}
	if len(parts) == 0 {
		return "Nothing is ticked."
	}
	return strings.Join(parts, "\n") + "\n\n" + s.CostLine()
}

// CostLine is decision 7 on screen: a rename is a re-copy, because the
// filename IS the device's locator, and a 2 GB re-copy nobody expected reads
// as a bug. On the bench library this line says 87 tracks and 2.3 GB, which
// is exactly the number a person should see before pressing Fix all and not
// afterwards.
func (s *State) CostLine() string {
	rep := s.Report
	if rep == nil {
		return "A scan says what would change, and what it would cost to sync."
	}
	// A cover written into a file changes the file, and the sync copies
	// a changed file again: the albums getting a cover (new or larger)
	// are part of the cost too.
	// The covers already written by a click are counted too: the files
	// changed, and copying them is still to come.
	covers := s.CoverTracks
	for key := range s.Choices().Art {
		if a, ok := rep.Album(key); ok {
			covers += a.Tracks
		}
	}
	if rep.RecopyTracks == 0 && rep.NewTracks == 0 && covers == 0 {
		return costNothing
	}
	if rep.RecopyTracks == 0 && rep.NewTracks == 0 {
		return fmt.Sprintf("%s track%s will be copied again on the next sync, for the new covers.",
			CountWord(covers), Plural(covers))
	}
	line := fmt.Sprintf("%s track%s will be re-copied to the iPod on the next sync (%s)",
		CountWord(rep.RecopyTracks), Plural(rep.RecopyTracks), ProseSize(rep.RecopyBytes))
	if rep.NewTracks > 0 {
		line += fmt.Sprintf(", and %d for the first time (%s)",
			rep.NewTracks, ProseSize(rep.NewBytes))
	}
	if covers > 0 {
		line += fmt.Sprintf(", plus %d for their new covers", covers)
	}
	return line + "."
}

// CountWord is a count that starts a sentence: spelled out up to twelve, so
// the sentence keeps its capital ("One thing to fix"), and the digits from
// thirteen up ("27 things to fix"). Zero is "No".
func CountWord(n int) string {
	if n >= 0 && n < len(countWords) {
		return countWords[n]
	}
	return fmt.Sprint(n)
}
