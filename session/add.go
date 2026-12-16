package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/BrandonDedolph/core-lib/syncer"
)

// Add to iPod is the other way to fill an iPod. A sync makes the iPod match
// one music folder; its index is rebuilt from that folder, so it is for a
// library kept on the computer. Add to iPod is for a few new albums: they
// are copied beside what is there, every album already on the iPod stays in
// its index, and nothing is ever removed. No music folder is needed.

// AddInput is one Add to iPod.
type AddInput struct {
	Folders  []string // albums, or folders of albums, picked by hand
	Dst      string   // the iPod's volume
	Free     int64    // the volume's free bytes, 0 if unknown
	TooOld   bool
	Settings SyncSettings
}

// AddInputFrom snapshots the model for an Add. UI goroutine.
func (s *State) AddInputFrom(c Config, folders []string) AddInput {
	var fs []string
	for _, f := range folders {
		if f = strings.TrimSpace(f); f != "" {
			fs = append(fs, f)
		}
	}
	return AddInput{Folders: fs, Dst: s.Device.Volume, Free: s.Device.Free,
		TooOld: s.FirmwareTooOld(), Settings: SyncSettingsFrom(c)}
}

// AddToIPod previews, asks, then copies. It is a sync as far as what runs
// next is concerned (a refresh, and an eject if that is set).
func (w *Workflows) AddToIPod(in AddInput) Task {
	switch {
	case len(in.Folders) == 0:
		return None("pick at least one folder to add")
	case in.Dst == "":
		return None("no iPod volume: plug the iPod in (disk mode: Select+Play)")
	}
	return Task{Kind: JobSync, Run: w.addJob(in)}
}

func (w *Workflows) addJob(in AddInput) Job {
	return func(ctx context.Context, emit func(Event)) error {
		if in.TooOld {
			_, err := w.ask(ctx, &Question{Kind: AskInfo, Title: "Update Core first",
				Body: UpperFirst(TooOldText) + ".", OK: "Close", Only: true})
			return err
		}
		o := in.Settings.Options("", in.Dst, emit)
		o.Add, o.Folders, o.Playlists = true, in.Folders, ""
		dry := o
		dry.DryRun = true
		emit(Event{Kind: EventProgress, Text: "reading the folders", Pct: -1})
		plan, err := w.Backend.Sync(ctx, dry, emit)
		if err != nil {
			return err
		}
		q := AddQuestion(plan, AlbumsFromPlan(plan), in.Free)
		answer, err := w.ask(ctx, q)
		if err != nil {
			return err
		}
		if !q.Yes(answer) {
			emit(Event{Kind: EventLog, Text: "add to iPod: nothing was copied"})
			return nil
		}
		plan, err = w.Backend.Sync(ctx, o, emit)
		w.noteSyncWrote(emit, err)
		if err == nil && plan != nil {
			emit(Event{Kind: EventLog, Text: fmt.Sprintf("added %d album%s; %d already on the iPod stay listed",
				plan.Albums, Plural(plan.Albums), plan.Kept)})
		}
		return err
	}
}

// AddQuestion is the Add to iPod preview: what will be copied, what was
// left out and why, and that the rest of the iPod stays as it is.
func AddQuestion(plan *syncer.Plan, albums []Album, free int64) *Question {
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
		mid := fmt.Sprintf("all %d track%s", a.Tracks, Plural(a.Tracks))
		if a.Copy != a.Tracks {
			mid = fmt.Sprintf("%d of %d tracks new", a.Copy, a.Tracks)
		}
		rows = append(rows, CardRow{Label: a.Title, Mid: mid, Value: BinarySize(a.Bytes)})
	}
	if n > previewMax {
		rows = append(rows, CardRow{Label: fmt.Sprintf("… and %d more", n-previewMax)})
	}
	var skipped []string
	if plan != nil && plan.Scan != nil {
		skipped = plan.Scan.Skipped
	}
	for _, s := range skipped {
		rows = append(rows, CardRow{Label: "Left out", Value: s})
	}
	kept := 0
	text := ""
	if plan != nil {
		kept = plan.Kept
		text = syncer.WindowPlan(plan)
	}
	if kept > 0 {
		rows = append(rows, CardRow{Label: "Already on the iPod",
			Value: fmt.Sprintf("%d album%s — stay as they are", kept, Plural(kept))})
	}
	if n == 0 {
		note := "Every album in those folders is on the iPod already."
		if len(albums) == 0 {
			note = "Nothing in those folders can go on the iPod."
		}
		return &Question{Kind: AskInfo, Title: "Nothing to add", Card: rows, Plan: text,
			Note: note + " Nothing was written.", OK: "Close", Only: true}
	}
	if free > 0 && bytes > free {
		return &Question{Kind: AskInfo, Title: "Not enough space on the iPod", Card: rows, Plan: text,
			Note: fmt.Sprintf("These need %s and the iPod has %s free. Nothing was written.",
				BinarySize(bytes), BinarySize(free)), OK: "Close", Only: true}
	}
	return &Question{
		Title: fmt.Sprintf("Add %d album%s to the iPod?", n, Plural(n)),
		Body:  CountLine(n, tracks, bytes),
		Card:  rows,
		Plan:  text,
		Note:  "Nothing on the iPod is removed or changed, and its playlists are left as they are.",
		OK:    "Add",
	}
}
