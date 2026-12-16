package session

import (
	"fmt"

	"github.com/BrandonDedolph/core-lib/syncer"
)

// The sync preview: what a sync will do, shown before it does it. The
// header's "Sync N albums" and the iPod tab's "Preview sync" both open it
// (startSyncPreview); its button runs the sync. Nothing on the iPod changes
// until that button is pressed.
//
// It says why, top to bottom: a card with one line per kind of work the plan
// holds (new albums, changed ones, renames, covers, playlists, the index,
// what is on the iPod and not in the folder), the albums to copy with the
// why in their middle column, and the plan itself — the same text `core
// sync --dry-run` prints — behind "Show the plan".

// previewMax is how many albums the preview lists before "… and N more".
const previewMax = 40

// PreviewQuestion is the preview for one plan. albums are the plan's tiles
// (AlbumsFromPlan); plan supplies the rest of the work and the text behind
// "Show the plan" and may be nil (albums only). src names the music folder
// in the total line; tooOld turns the button off for an iPod whose firmware
// cannot read what a sync writes. info reads a path on the iPod that is not
// in the folder (pathInfo; nil means pathInfo, a test passes its own).
func PreviewQuestion(plan *syncer.Plan, albums []Album, src string, tooOld bool, info func(string) (int64, bool)) *Question {
	var rows []CardRow
	n, tracks := 0, 0
	var bytes int64
	for _, a := range albums {
		if a.Copy == 0 {
			continue
		}
		n++
		tracks += a.Copy
		bytes += a.Bytes
		if n > previewMax {
			continue
		}
		mid := fmt.Sprintf("%d of %d tracks", a.Copy, a.Tracks)
		if a.Copy == a.Tracks {
			mid = fmt.Sprintf("all %d track%s", a.Tracks, Plural(a.Tracks))
		}
		mid += " · " + AlbumWhy(a)
		rows = append(rows, CardRow{Label: a.Title, Mid: mid, Value: BinarySize(a.Bytes)})
	}
	if n > previewMax {
		rows = append(rows, CardRow{Label: fmt.Sprintf("… and %d more", n-previewMax)})
	}
	card, work := PreviewCard(plan, albums, info)
	text := ""
	if plan != nil {
		text = syncer.WindowPlan(plan)
	}

	if n == 0 {
		if !work {
			req := &Question{
				Title: "Everything is on the iPod",
				Note:  "Your music folder (" + SourceName(src) + ") and the iPod match: a sync would copy nothing.",
				Plan:  text,
				OK:    "Close",
				Only:  true,
			}
			// Nothing to do, but what is on the iPod and not in the
			// folder is still worth saying.
			for _, r := range card {
				if r.Label == previewStaysLabel {
					req.Card = []CardRow{r}
				}
			}
			return req
		}
		req := &Question{
			Title: "Nothing to copy",
			Card:  card,
			Plan:  text,
			Note:  "Nothing has been written. Your music is on the iPod already; Sync does the rest of the work above.",
			OK:    "Sync",
		}
		if tooOld {
			req.Note = "Nothing has been written. " + UpperFirst(TooOldText) + "."
			req.OK, req.Only = "Close", true
		}
		return req
	}
	total := fmt.Sprintf("%d track%s", tracks, Plural(tracks))
	if bytes > 0 {
		total += " · " + BinarySize(bytes)
	}
	total += " · from " + SourceName(src)
	req := &Question{
		Title: fmt.Sprintf("Preview: %d album%s to copy", n, Plural(n)),
		Card:  card,
		Items: rows,
		Total: total,
		Plan:  text,
		Note:  "Nothing has been written. Sync copies these to Music/ on the iPod and rebuilds the index.",
		OK:    fmt.Sprintf("Sync %d album%s", n, Plural(n)),
	}
	if tooOld {
		req.Note = "Nothing has been written. " + UpperFirst(TooOldText) + "."
		req.OK, req.Only = "Close", true
	}
	return req
}

// The card's labels.
const (
	previewNewLabel      = "New on the iPod"
	previewChangedLabel  = "Changed since the last sync"
	previewRenamedLabel  = "Renamed on the iPod"
	previewCoversLabel   = "Covers to render"
	previewPlaylistLabel = "Playlists"
	previewIndexLabel    = "Index"
	previewStaysLabel    = "On the iPod, not in your folder"
	previewFilesLabel    = "Device files"
)

// DeviceFilesToCreate counts the device files the plan creates: the three
// in the volume root and the On-The-Go slot playlists that are missing.
func DeviceFilesToCreate(p *syncer.Plan) int {
	n := len(p.OTGSlots)
	for _, b := range []bool{p.Config, p.Log, p.OTG} {
		if b {
			n++
		}
	}
	return n
}

// AlbumWhy is the album row's why: "changed" when any of its copies is of a
// file the iPod has another version of, else "new".
func AlbumWhy(a Album) string {
	if a.Changed > 0 {
		return "changed"
	}
	return "new"
}

// PreviewCard is the card's lines — only the ones that apply — and whether
// the plan has work for a sync to do beyond copies: covers, playlists, a
// changed index or renames. (What is on the iPod and not in the folder is
// a line, not work: a sync leaves it.)
func PreviewCard(plan *syncer.Plan, albums []Album, info func(string) (int64, bool)) ([]CardRow, bool) {
	var rows []CardRow
	var newA, newT, chA, chT, renamed int
	var newB, chB int64
	for _, a := range albums {
		renamed += a.Renamed
		if a.Copy == 0 {
			continue
		}
		if a.Changed > 0 {
			chA, chT, chB = chA+1, chT+a.Copy, chB+a.Bytes
		} else {
			newA, newT, newB = newA+1, newT+a.Copy, newB+a.Bytes
		}
	}
	if newA > 0 {
		rows = append(rows, CardRow{Label: previewNewLabel, Value: CountLine(newA, newT, newB)})
	}
	if chA > 0 {
		rows = append(rows, CardRow{Label: previewChangedLabel, Value: CountLine(chA, chT, chB)})
	}
	if renamed > 0 {
		rows = append(rows, CardRow{Label: previewRenamedLabel, Value: fmt.Sprintf("%d track%s", renamed, Plural(renamed))})
	}
	work := renamed > 0
	if plan == nil {
		return rows, work
	}
	covers := 0
	for _, a := range plan.Art {
		if a.Write {
			covers++
		}
	}
	if covers > 0 {
		work = true
		rows = append(rows, CardRow{Label: previewCoversLabel, Value: fmt.Sprintf("%d album%s", covers, Plural(covers))})
	}
	pls := 0
	for _, pl := range plan.Playlists {
		if !pl.Unchanged {
			pls++
		}
	}
	if pls > 0 {
		work = true
		rows = append(rows, CardRow{Label: previewPlaylistLabel, Value: fmt.Sprintf("%d to write", pls)})
	}
	// An index of no bytes is a plan that planned none (a test's, or a
	// canned one's): there is nothing to say about it.
	if plan.Index.Size > 0 {
		v := "unchanged"
		if !plan.Index.Unchanged {
			work = true
			v = fmt.Sprintf("rewritten, %d song%s", plan.Index.Records, Plural(plan.Index.Records))
		}
		rows = append(rows, CardRow{Label: previewIndexLabel, Value: v})
	}
	// The device files a first sync creates — CORECFG.DAT, CORELOG.BIN,
	// COREOTG.DAT and the On-The-Go slots — are writes too: a plan with
	// nothing to copy and one of these to create is not "everything is on
	// the iPod".
	if files := DeviceFilesToCreate(plan); files > 0 {
		work = true
		rows = append(rows, CardRow{Label: previewFilesLabel, Value: fmt.Sprintf("%d to create", files)})
	}
	if k := len(plan.Prune); k > 0 {
		if info == nil {
			info = PathInfo
		}
		albumsOnly := true
		for _, p := range plan.Prune {
			_, dir := info(p)
			if _, isAlbum := PruneLabel(p, dir); !isAlbum {
				albumsOnly = false
				break
			}
		}
		noun := "item"
		if albumsOnly {
			noun = "album"
		}
		// Not "stay": the files do, but the index a sync writes is built
		// from the folder alone, so the iPod stops listing them.
		v := fmt.Sprintf("%d %ss drop off the iPod's list — their files stay; Sync and remove deletes them", k, noun)
		if k == 1 {
			v = fmt.Sprintf("1 %s drops off the iPod's list — its files stay; Sync and remove deletes it", noun)
		}
		rows = append(rows, CardRow{Label: previewStaysLabel, Value: v})
	}
	return rows, work
}

// CountLine is "3 albums · 31 tracks · 1.2 GB".
func CountLine(albums, tracks int, bytes int64) string {
	s := fmt.Sprintf("%d album%s · %d track%s", albums, Plural(albums), tracks, Plural(tracks))
	if bytes > 0 {
		s += " · " + BinarySize(bytes)
	}
	return s
}

// BinarySize is humanBinary as one string, "" for nothing.
func BinarySize(n int64) string {
	if n <= 0 {
		return ""
	}
	v, unit := HumanBinary(n)
	return v + " " + unit
}

// PreviewLog is the log's line for one album the preview would copy:
// "would copy X — 3 of 10 tracks, 90.0 MB, changed (2 changed, 1 new)".
func PreviewLog(a Album, size string) string {
	why := AlbumWhy(a)
	if a.Changed > 0 && a.New > 0 {
		why += fmt.Sprintf(" (%d changed, %d new)", a.Changed, a.New)
	}
	return fmt.Sprintf("would copy %s — %d of %d tracks, %s, %s", a.Title, a.Copy, a.Tracks, size, why)
}

func UpperFirst(s string) string {
	if s == "" {
		return s
	}
	if c := s[0]; c >= 'a' && c <= 'z' {
		return string(c-'a'+'A') + s[1:]
	}
	return s
}
