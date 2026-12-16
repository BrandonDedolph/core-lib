package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BrandonDedolph/core-lib/devicefs"
	"github.com/BrandonDedolph/core-lib/syncer"
)

// The gates: what stands between a click and a destructive write.
//
// A write to the firmware partition (Flash, Update, Install) is confirmed in
// one dialog that says WHICH iPod, in words a person can check against the
// thing in their hand — name, model, serial, which disk on this PC, how much
// is written — and then asks for a deliberate gesture: a two-second
// press-and-hold. The hold IS the confirmation: the app answers the
// flasher's typed-path prompt with the path it already identified — after
// checking that the flasher is asking about that same path. Hardware Core
// has not been tested on is not written from the app at all (ErrUntested).
//
// Sync and remove lists the albums it would delete and says how many on its
// button. No typed word: the list is the confirmation.

// HoldDuration is how long the write button must be held.
const HoldDuration = 2 * time.Second

// WriteGate is what a write job reads from the model on the UI goroutine,
// before it starts, for the question it will raise on its own goroutine.
type WriteGate struct {
	Title string
	Dev   Device
	CLI   string // the core CLI that does an elevated write, if any
	Image string // the image file, once it is known
}

// Gate snapshots the model for one write. UI goroutine.
func (s *State) Gate(title string) WriteGate {
	return WriteGate{Title: title, Dev: s.Device, CLI: s.CLIPath}
}

// IdentityCard is the five lines that say which iPod this is.
func IdentityCard(d Device, imageBytes int64) []CardRow {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		name = ModelWords(d.Model)
	}
	writes := "the firmware image"
	if imageBytes > 0 {
		v, unit := HumanBinary(imageBytes)
		writes = v + " " + unit + " of firmware"
	}
	rows := []CardRow{
		{Label: "Name", Value: name},
		{Label: "Model", Value: ModelWords(d.Model)},
	}
	if d.Serial != "" {
		rows = append(rows, CardRow{Label: "Serial", Value: d.Serial})
	}
	rows = append(rows,
		CardRow{Label: "Disk", Value: DiskLine(d)},
		CardRow{Label: "Writes", Value: writes + " · the partition is backed up first and read back after"},
	)
	return rows
}

// physicalDriveRE is Windows' disk number in a \\.\PhysicalDriveN path.
var physicalDriveRE = regexp.MustCompile(`(?i)PhysicalDrive(\d+)$`)

// DiskLine is "Disk 2 (as Disk Management numbers it) · 74.5 GB" on Windows
// — PhysicalDriveN is 0-based, the same number Disk Management shows, so
// that is the name a person can check it against — and the device path
// elsewhere (/dev/sdb, /dev/disk4).
func DiskLine(d Device) string {
	size := ""
	if d.Size > 0 {
		v, unit := HumanBinary(d.Size)
		size = " · " + v + " " + unit
	}
	if m := physicalDriveRE.FindStringSubmatch(d.Path); m != nil {
		return "Disk " + m[1] + " (as Disk Management numbers it)" + size
	}
	if d.Path != "" {
		return d.Path + size
	}
	return "this disk" + size
}

// WriteNote is the sentence under the card.
const WriteNote = "Nothing on the music volume changes. If anything goes wrong, hold Select+Menu, " +
	"then Select+Play at the Apple logo: that is disk mode, it is in ROM, and this window " +
	"will find the iPod again."

// ErrUntested is the app's answer to a firmware write on hardware Core has
// not been tested on. The flasher refuses such a write before it asks
// (flasher.gateHardware) unless --untested-hardware is given, and the app
// never gives it: the command line is the one place to take that risk.
var ErrUntested = errors.New("this iPod is not hardware Core has been tested on, so the app will not " +
	"write firmware to it — the command line can, with --untested-hardware " +
	"(core flash --untested-hardware <image>, or core install --untested-hardware)")

// RemovalQuestion is Sync and remove's second step: what would be deleted, one
// row per path the prune will remove, labelled by what it is — an album
// folder, a file inside an album that stays, or a playlist — with its size,
// the total, and a button that counts what it deletes: "Delete 3 albums and
// sync" when every entry is an album folder, "Delete 4 items and sync"
// otherwise. info reads one path's size and whether it is a directory
// (pathInfo; a test passes its own).
func RemovalQuestion(plan *syncer.Plan, info func(string) (int64, bool)) *Question {
	const maxRows = 12
	var rows []CardRow
	albums := true
	for i, p := range plan.Prune {
		size, dir := info(p)
		label, isAlbum := PruneLabel(p, dir)
		if !isAlbum {
			albums = false
		}
		if i >= maxRows {
			continue
		}
		v := ""
		if size > 0 {
			n, unit := HumanBinary(size)
			v = n + " " + unit
		}
		rows = append(rows, CardRow{Label: label, Value: v})
	}
	if n := len(plan.Prune); n > maxRows {
		rows = append(rows, CardRow{Label: fmt.Sprintf("… and %d more", n-maxRows)})
	}
	n := len(plan.Prune)
	noun := fmt.Sprintf("%d item%s", n, Plural(n))
	if albums {
		noun = fmt.Sprintf("%d album%s", n, Plural(n))
	}
	total := noun
	if plan.PruneBytes > 0 {
		v, unit := HumanBinary(plan.PruneBytes)
		total += " · " + v + " " + unit
	}
	return &Question{
		Title: "Delete these from the iPod?",
		Items: rows,
		Total: total + " will be deleted from the iPod",
		Note:  "These are on the iPod but not in your music folder. The sync runs right after.",
		OK:    "Delete " + noun + " and sync",
	}
}

// PruneLabel says what one pruned path is, relative to Music: an album
// folder (the name itself), a file inside an album that stays ("01.flac,
// in Album"), a playlist ("x.m3u8, a playlist"), or a loose file in Music.
// isAlbum is true only for an album folder.
func PruneLabel(p string, dir bool) (label string, isAlbum bool) {
	parts := strings.FieldsFunc(filepath.ToSlash(p), func(r rune) bool { return r == '/' || r == '\\' })
	rel := parts
	for i, s := range parts {
		if strings.EqualFold(s, "Music") {
			rel = parts[i+1:]
		}
	}
	switch {
	case len(rel) == 0:
		return p, false
	case len(rel) >= 2 && strings.EqualFold(rel[0], devicefs.PlaylistDir):
		return rel[len(rel)-1] + ", a playlist", false
	case len(rel) == 1 && dir:
		return rel[0], true
	case len(rel) == 1:
		return rel[0] + ", a file in Music", false
	default:
		return rel[len(rel)-1] + ", in " + rel[0], false
	}
}

// PathInfo is a pruned path's size (a directory's files, as the syncer
// counts them) and whether it is a directory.
func PathInfo(p string) (int64, bool) {
	fi, err := os.Stat(p)
	if err != nil {
		return 0, false
	}
	if fi.IsDir() {
		return syncer.TreeSize(p), true
	}
	return fi.Size(), false
}
