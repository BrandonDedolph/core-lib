package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/BrandonDedolph/core-lib/artfetch"
	"github.com/BrandonDedolph/core-lib/disk"
	"github.com/BrandonDedolph/core-lib/doctor"
	"github.com/BrandonDedolph/core-lib/flasher"
	"github.com/BrandonDedolph/core-lib/fwpart"
	"github.com/BrandonDedolph/core-lib/ghrelease"
	"github.com/BrandonDedolph/core-lib/installer"
	"github.com/BrandonDedolph/core-lib/librarian"
	"github.com/BrandonDedolph/core-lib/library"
	"github.com/BrandonDedolph/core-lib/loudness"
	"github.com/BrandonDedolph/core-lib/organizer"
	"github.com/BrandonDedolph/core-lib/syncer"
	"github.com/BrandonDedolph/core-lib/version"
)

// Workflows is what the buttons do, with no buttons in it: one constructor
// per job, each returning a Job for Runner.Start. Everything a job needs
// from the model is passed in when it is built — on the UI goroutine — so
// a job never reads State from its own goroutine. What a job finds out
// comes back two ways: Events (the log, progress, done) through emit, and
// results through Publish, which the front end folds into State on its UI
// goroutine (ApplyResult does the folding both front ends share).
//
// The order of things inside each job — the dry run before Sync and
// remove deletes anything, the identity check before a write, the read
// back after one — is the behaviour, and it lives here once.
type Workflows struct {
	Backend Backend
	Ask     Asker
}

// Job is one unit of work, as Runner.Start takes it.
type Job = func(ctx context.Context, emit func(Event)) error

// Task is a Job with the kind it runs as: Runner.Start(t.Kind, t.Run). The
// kind matters beyond the label — Sequencer.AfterJob decides what follows
// by it (a refresh and maybe an eject after JobSync and JobSyncPrune) — so
// it travels with the job rather than being chosen again by each front end.
// A zero Task (Run == nil) means there is nothing to start: a constructor
// returns one when its precondition does not hold, and Reason says why.
type Task struct {
	Kind   JobKind
	Run    Job
	Reason string
}

// None is the Task for "nothing to do", with the reason a front end may log.
func None(reason string) Task { return Task{Reason: reason} }

// The results a job publishes, as EventResult events (see publish).
type (
	// ResultDevice is a fresh read of the iPod and its library.
	ResultDevice struct {
		Dev Device
		Lib Library
	}
	// ResultRelease is the latest firmware release, or why it is unknown.
	ResultRelease struct{ Rel Release }
	// ResultBackups is what the backup folder holds for this iPod.
	ResultBackups struct{ Backups Backups }
	// ResultPlan is a sync plan; Synced says it was executed, not only
	// planned.
	ResultPlan struct {
		Plan   *syncer.Plan
		Synced bool
	}
	// ResultSyncWrote says a real sync finished with no error (the
	// moment "eject when a sync finishes" acts on).
	ResultSyncWrote struct{}
	// ResultNotice is a one-line outcome for the header.
	ResultNotice struct{ Text string }
	// ResultRenamed is a finished rename: the friendly name for the
	// config, and the label the volume now carries.
	ResultRenamed struct{ Serial, Name, Label string }
	// ResultApp is a newer release of the running program.
	ResultApp struct{ Tag, URL string }
	// ResultDeviceLog is one read of the iPod's own log.
	ResultDeviceLog struct {
		Volume string
		Boots  []doctor.BootLog
		Err    error
	}
	// ResultReport, ResultCandidates, ResultFix and ResultUndo are the
	// library manager's four results.
	ResultReport     struct{ Report *librarian.Report }
	ResultCandidates struct {
		Cands map[librarian.AlbumKey][]artfetch.Candidate
	}
	ResultFix  struct{ Res *librarian.Result }
	ResultUndo struct{ Rep *organizer.UndoReport }
	// ResultAppUpdated: the program was replaced by Tag; Exe is the new
	// file, to start in place of this one.
	ResultAppUpdated struct{ Tag, Exe string }
)

// publish sends a result down the job's own event stream, so it reaches
// the front end before the job's EventDone.
func publish(emit func(Event), v any) {
	emit(Event{Kind: EventResult, Result: v})
}

func (w *Workflows) ask(ctx context.Context, q *Question) (string, error) {
	if w.Ask == nil {
		return "", errors.New("this front end cannot ask questions")
	}
	return w.Ask.Ask(ctx, q)
}

// --- reading -------------------------------------------------------------

// Refresh identifies the iPod and reads its volume, its backups and its
// own log. Read-only.
func (w *Workflows) refreshJob() Job {
	return func(ctx context.Context, emit func(Event)) error {
		emit(Event{Kind: EventProgress, Text: "looking for an iPod", Pct: -1})
		dev, lib, err := w.Backend.Refresh(ctx)
		if err != nil {
			return err
		}
		publish(emit, ResultDevice{dev, lib})
		if !dev.Found {
			emit(Event{Kind: EventLog, Text: "no iPod found: " + dev.Err})
			return nil
		}
		w.readBackups(ctx, dev.Serial, emit)
		if dev.Volume != "" {
			w.ReadDeviceLog(ctx, dev.Volume, emit)
		}
		emit(Event{Kind: EventLog, Text: fmt.Sprintf("device: %s — %s, %s",
			dev.Path, dev.Model, disk.HumanSize(dev.Size))})
		if dev.Installed.Description != "" {
			emit(Event{Kind: EventLog, Text: "firmware: " + dev.Installed.Description})
		}
		if dev.Installed.Kind == fwpart.Other {
			emit(Event{Kind: EventLog, Text: "install: Apple's firmware is saved first, as " +
				AppleBackupName(dev.Serial) + "; then the image is written and read back, and " +
				"CORECFG.DAT, CORELOG.BIN and Music\\ are created on " + dev.Volume +
				" (the firmware can overwrite those files but cannot create them)"})
		}
		return nil
	}
}

// ReadDeviceLog reads CORELOG.BIN and publishes it. It is part of Refresh
// and also run on its own; it never runs during a write (the caller's job).
func (w *Workflows) ReadDeviceLog(ctx context.Context, vol string, emit func(Event)) {
	boots, err := w.Backend.ReadDeviceLog(ctx, vol)
	publish(emit, ResultDeviceLog{Volume: vol, Boots: boots, Err: err})
}

func (w *Workflows) readBackups(ctx context.Context, serial string, emit func(Event)) {
	apple, n, dir := w.Backend.Backups(ctx, serial)
	publish(emit, ResultBackups{Backups{Apple: apple, Count: n, Dir: dir}})
}

// readBack is the tail every write shares — Flash, Update, Install: read
// the device again, so what is shown is what is on the iPod now.
func (w *Workflows) readBack(ctx context.Context, emit func(Event)) error {
	dev, lib, err := w.Backend.Refresh(ctx)
	if err != nil {
		return err
	}
	publish(emit, ResultDevice{dev, lib})
	if dev.Found {
		w.readBackups(ctx, dev.Serial, emit)
	}
	now := dev.Installed.Description
	if now == "" {
		now = dev.Firmware
	}
	if now != "" {
		emit(Event{Kind: EventLog, Text: "firmware now: " + now})
	}
	return nil
}

// Check asks GitHub for the latest firmware release; withApp also asks
// whether a newer release of the running program is out. A failure is a
// log line, not a failed job: nobody asked for a network request to
// succeed.
func (w *Workflows) checkJob(withApp bool) Job {
	running := version.Version
	return func(ctx context.Context, emit func(Event)) error {
		if withApp {
			defer w.checkApp(ctx, running, emit)
		}
		emit(Event{Kind: EventProgress, Text: "asking GitHub", Pct: -1})
		rel, err := w.Backend.Release(ctx)
		if err != nil {
			rel.Checked, rel.Err = true, err.Error()
		}
		publish(emit, ResultRelease{rel})
		if err != nil {
			emit(Event{Kind: EventLog, Text: "could not check for updates: " + FirstLine(err.Error())})
			return nil
		}
		emit(Event{Kind: EventLog, Text: "latest release: " + rel.Tag + " (" + rel.Asset + ")"})
		if rel.Notes != "" {
			emit(Event{Kind: EventLog, Text: "--- release notes ---\n" + rel.Notes + "\n--- end ---"})
		}
		return nil
	}
}

func (w *Workflows) checkApp(ctx context.Context, running string, emit func(Event)) {
	tag, url, err := w.Backend.AppRelease(ctx)
	if err != nil {
		emit(Event{Kind: EventLog, Text: "could not check for a newer app: " + FirstLine(err.Error())})
		return
	}
	if ghrelease.AppNewer(tag, running) {
		publish(emit, ResultApp{tag, url})
	}
}

// --- syncing -------------------------------------------------------------

// SyncSettings are the Settings a sync reads, taken when the job starts.
type SyncSettings struct {
	Verify    bool
	Playlists string
	GenreMap  string
	// LoudnessCache is the file the ReplayGain measurements are kept in
	// between syncs; empty measures every album every time.
	LoudnessCache string
}

// loudnessCachePath names the measurement cache. A variable so the tests
// keep theirs out of the user's cache directory.
var loudnessCachePath = loudness.DefaultCachePath

// SyncSettingsFrom reads them out of a Config.
func SyncSettingsFrom(c Config) SyncSettings {
	s := SyncSettings{Verify: c.VerifySync, Playlists: strings.TrimSpace(c.PlaylistsDir),
		GenreMap: strings.TrimSpace(c.GenreMap)}
	if p, err := loudnessCachePath(); err == nil {
		s.LoudnessCache = p
	}
	return s
}

// Options is the syncer.Options a sync runs with. A genre map that does
// not load is a log line and the built-in map, never a refusal.
func (s SyncSettings) Options(src, dst string, emit func(Event)) syncer.Options {
	o := syncer.Options{Src: src, Dst: dst, GenreMap: library.GenreMapEmbedded,
		Verify: s.Verify, Playlists: s.Playlists}
	if s.LoudnessCache != "" {
		o.Loudness = loudness.OpenCache(s.LoudnessCache)
	}
	if s.GenreMap != "" {
		if _, err := library.LoadGenreMap(s.GenreMap); err != nil {
			emit(Event{Kind: EventLog, Text: "genre map: " + FirstLine(err.Error()) + "; using the built-in one"})
		} else {
			o.GenreMap = s.GenreMap
		}
	}
	return o
}

// SyncInput is what a sync job reads from the model when it starts.
type SyncInput struct {
	Src, Dst string
	TooOld   bool
	Settings SyncSettings
}

// SyncInputFrom snapshots the model for a sync. UI goroutine.
func (s *State) SyncInputFrom(c Config) SyncInput {
	return SyncInput{Src: strings.TrimSpace(s.Source), Dst: s.Device.Volume,
		TooOld: s.FirmwareTooOld(), Settings: SyncSettingsFrom(c)}
}

func (in SyncInput) check() error {
	if in.Src == "" {
		return fmt.Errorf("no music folder: choose it on the Fix tab")
	}
	if in.Dst == "" {
		return fmt.Errorf("no iPod volume: plug the iPod in (disk mode: Select+Play) — Core finds it on its own")
	}
	return nil
}

// DryRun plans a sync and publishes the plan: what the album list marks
// new and changed. Nothing is written.
func (w *Workflows) dryRunJob(in SyncInput) Job {
	return func(ctx context.Context, emit func(Event)) error {
		if err := in.check(); err != nil {
			return err
		}
		o := in.Settings.Options(in.Src, in.Dst, emit)
		o.DryRun = true
		plan, err := w.Backend.Sync(ctx, o, emit)
		w.publishPlan(emit, plan, false)
		return err
	}
}

// SyncPreview is the sync a person starts: plan first, show what the plan
// would do and why, and sync only on yes. why is logged first (Repair's
// findings).
func (w *Workflows) syncPreviewJob(in SyncInput, why []string) Job {
	return func(ctx context.Context, emit func(Event)) error {
		for _, l := range why {
			emit(Event{Kind: EventLog, Text: l})
		}
		if err := in.check(); err != nil {
			return err
		}
		o := in.Settings.Options(in.Src, in.Dst, emit)
		dry := o
		dry.DryRun = true
		emit(Event{Kind: EventProgress, Text: "working out what to copy", Pct: -1})
		plan, err := w.Backend.Sync(ctx, dry, emit)
		w.publishPlan(emit, plan, false)
		if err != nil {
			return err
		}
		albums := AlbumsFromPlan(plan)
		for _, a := range albums {
			if a.Copy > 0 {
				emit(Event{Kind: EventLog, Text: PreviewLog(a, disk.HumanSize(a.Bytes))})
			}
			if a.Renamed > 0 {
				emit(Event{Kind: EventLog, Text: fmt.Sprintf("would rename %d track%s in %s to their right spelling",
					a.Renamed, Plural(a.Renamed), a.Title)})
			}
		}
		q := PreviewQuestion(plan, albums, in.Src, in.TooOld, nil)
		answer, err := w.ask(ctx, q)
		if err != nil {
			return err
		}
		if !q.Yes(answer) {
			emit(Event{Kind: EventLog, Text: "preview only: nothing was copied"})
			return nil
		}
		plan, err = w.Backend.Sync(ctx, o, emit)
		w.publishPlan(emit, plan, err == nil)
		w.noteSyncWrote(emit, err)
		return err
	}
}

// Repair is the Summary's Repair: a sync, through the same preview, with
// the findings that asked for it logged first. Nothing patches the iPod by
// hand. It returns nil when nothing a sync fixes is wrong.
func (w *Workflows) repairJob(in SyncInput, lib Library) Job {
	if lib.Repair == doctor.RepairNone {
		return nil
	}
	var why []string
	for _, f := range lib.Findings {
		line := "repair: " + f.Text
		if len(f.Names) > 0 {
			line += " (" + strings.Join(f.Names, "; ")
			if f.N > len(f.Names) {
				line += fmt.Sprintf("; … and %d more", f.N-len(f.Names))
			}
			line += ")"
		}
		if f.Repair == doctor.RepairNone {
			line += " — not a sync's to fix: " + f.Fix
		}
		why = append(why, line)
	}
	return w.syncPreviewJob(in, why)
}

// SyncAndRemove is Sync and remove: say what removing means, dry-run to
// get the real list, show that list, and only then delete and sync.
// Nothing is deleted on the strength of a number nobody has seen.
func (w *Workflows) syncAndRemoveJob(in SyncInput) Job {
	return func(ctx context.Context, emit func(Event)) error {
		if err := in.check(); err != nil {
			return err
		}
		if in.TooOld {
			return fmt.Errorf("%s", TooOldText)
		}
		o := in.Settings.Options(in.Src, in.Dst, emit)
		intro := &Question{
			Title: "Sync and remove deletes music",
			Body: "Sync and remove deletes every album on the iPod that your music folder " +
				"(" + SourceName(in.Src) + ") does not have, with its covers. A preview comes next " +
				"and lists exactly what would go.",
			OK: "Show me the list",
		}
		answer, err := w.ask(ctx, intro)
		if err != nil {
			return err
		}
		if !intro.Yes(answer) {
			return fmt.Errorf("cancelled before the preview")
		}
		dry := o
		dry.DryRun, dry.Prune = true, true
		plan, err := w.Backend.Sync(ctx, dry, emit)
		if err != nil {
			return err
		}
		if len(plan.Prune) == 0 {
			emit(Event{Kind: EventLog, Text: "nothing to remove; running a plain sync instead"})
			plan, err := w.Backend.Sync(ctx, o, emit)
			w.publishPlan(emit, plan, err == nil)
			w.noteSyncWrote(emit, err)
			return err
		}
		for _, p := range plan.Prune {
			emit(Event{Kind: EventLog, Text: "would remove " + p})
		}
		q := RemovalQuestion(plan, PathInfo)
		q.Danger = true
		answer, err = w.ask(ctx, q)
		if err != nil {
			return err
		}
		if !q.Yes(answer) {
			return fmt.Errorf("cancelled: nothing was deleted")
		}
		o.Prune, o.Yes = true, true
		plan, err = w.Backend.Sync(ctx, o, emit)
		w.publishPlan(emit, plan, err == nil)
		w.noteSyncWrote(emit, err)
		return err
	}
}

func (w *Workflows) publishPlan(emit func(Event), plan *syncer.Plan, synced bool) {
	if plan != nil {
		publish(emit, ResultPlan{plan, synced})
	}
}

func (w *Workflows) noteSyncWrote(emit func(Event), err error) {
	if err == nil {
		publish(emit, ResultSyncWrote{})
	}
}

// --- writing firmware ----------------------------------------------------

// ConfirmWrite is the flasher's Confirm for one write: the AskWrite
// question, refused outright for untested hardware or when the flasher is
// asking about a different path than the one identified.
func (w *Workflows) ConfirmWrite(ctx context.Context, plan *strings.Builder, g WriteGate) func(prompt string) (string, error) {
	return func(prompt string) (string, error) {
		want, ok := flasher.ConfirmTarget(prompt)
		if !ok {
			return "", fmt.Errorf("the flasher's confirmation prompt is not in the form Core knows: %q", prompt)
		}
		if !g.Dev.Tested {
			return "", ErrUntested
		}
		if want != g.Dev.Path {
			return "", fmt.Errorf("the flasher asked to write %s, but this iPod was identified as %s — refusing",
				want, g.Dev.Path)
		}
		var size int64
		if fi, err := os.Stat(g.Image); err == nil {
			size = fi.Size()
		}
		q := &Question{
			Kind:   AskWrite,
			Title:  g.Title,
			Card:   IdentityCard(g.Dev, size),
			Note:   WriteNote,
			Plan:   strings.TrimSpace(Tail(plan.String(), 60)),
			OK:     "Write",
			Danger: true,
			Want:   g.Dev.Path,
		}
		if runtime.GOOS == "windows" && !g.Dev.Elevated && g.CLI != "" {
			q.Note += " Windows will ask for permission to run " + FileBase(g.CLI) + ", which does the write."
		}
		answer, err := w.ask(ctx, q)
		if err == nil && !q.Yes(answer) {
			return "", errors.New("cancelled: nothing was written")
		}
		return answer, err
	}
}

// TeePlan splits a job's log events two ways: on to the front end, and
// into the buffer the write question shows as the plan — the flasher's
// own words, which are what the person is agreeing to.
func TeePlan(emit func(Event)) (*strings.Builder, func(Event)) {
	plan := &strings.Builder{}
	return plan, func(e Event) {
		if e.Kind == EventLog {
			plan.WriteString(e.Text)
		}
		emit(e)
	}
}

func (w *Workflows) flashFile(ctx context.Context, file string, g WriteGate, emit func(Event)) error {
	plan, tee := TeePlan(emit)
	return w.Backend.Flash(ctx, file, w.ConfirmWrite(ctx, plan, g), tee)
}

// Update downloads the release, writes it behind the gate and reads back.
func (w *Workflows) updateJob(g WriteGate, rel Release) Job {
	installed := InstalledTag(g.Dev.Firmware)
	if g.Title == "" {
		g.Title = "Update this iPod to Core " + rel.Tag + "?"
	}
	return func(ctx context.Context, emit func(Event)) error {
		if !g.Dev.Tested {
			return ErrUntested
		}
		if !rel.Checked || rel.Tag == "" {
			return fmt.Errorf("no release known yet: check for updates first")
		}
		if installed != "" && installed == rel.Tag {
			emit(Event{Kind: EventLog, Text: "the iPod already runs " + installed +
				"; continuing will write the same version again"})
		}
		file, err := w.Backend.Download(ctx, rel, emit)
		if err != nil {
			return err
		}
		g.Image = file
		if err := w.flashFile(ctx, file, g, emit); err != nil {
			return err
		}
		return w.readBack(ctx, emit)
	}
}

// Flash writes an image file of the person's own, behind the gate.
func (w *Workflows) flashJob(g WriteGate, file string) Job {
	g.Image = file
	if g.Title == "" {
		g.Title = "Write " + FileBase(file) + " to this iPod?"
	}
	return func(ctx context.Context, emit func(Event)) error {
		if file == "" {
			return fmt.Errorf("no image: give a path to a .ipod or .bin file")
		}
		if !g.Dev.Tested {
			return ErrUntested
		}
		if err := w.flashFile(ctx, file, g, emit); err != nil {
			return err
		}
		return w.readBack(ctx, emit)
	}
}

// Install puts Core on an iPod still running Apple's firmware: file, or
// the latest release (downloaded and verified here, before anything is
// written). It ends with a read-back: what the front end shows next is
// decided by what is on the iPod, not by what was meant to be.
func (w *Workflows) installJob(g WriteGate, rel Release, file string) Job {
	return func(ctx context.Context, emit func(Event)) error {
		if !g.Dev.Tested {
			return ErrUntested
		}
		image := file
		if image == "" {
			if !rel.Checked || rel.Tag == "" {
				got, err := w.Backend.Release(ctx)
				publish(emit, ResultRelease{got})
				if err != nil {
					return err
				}
				rel = got
			}
			var err error
			if image, err = w.Backend.Download(ctx, rel, emit); err != nil {
				return err
			}
		}
		g.Image = image
		if file != "" {
			g.Title = "Install Core from " + FileBase(file) + " on this iPod?"
		} else {
			g.Title = "Install Core " + rel.Tag + " on this iPod?"
		}
		plan, tee := TeePlan(emit)
		res, err := w.Backend.Install(ctx, installer.Options{Image: image}, tee, w.ConfirmWrite(ctx, plan, g))
		if err != nil {
			return err
		}
		if res != nil && res.Flash != nil && res.Flash.Aborted {
			return fmt.Errorf("aborted: the confirmation did not match")
		}
		if res != nil && res.Flash != nil {
			if apple := res.Flash.AppleBackup(); apple != "" {
				emit(Event{Kind: EventLog, Text: "Apple's firmware is kept at " + apple +
					" — `core flash --from-backup " + apple + "` puts it back"})
			}
		}
		return w.readBack(ctx, emit)
	}
}

// Backup saves the firmware partition to the backup folder.
func (w *Workflows) backupJob(serial string) Job {
	return func(ctx context.Context, emit func(Event)) error {
		path, err := w.Backend.Backup(ctx, emit)
		if err != nil {
			return err
		}
		emit(Event{Kind: EventLog, Text: "backup written: " + path})
		publish(emit, ResultNotice{"Backed up to " + path})
		w.readBackups(ctx, serial, emit)
		return nil
	}
}

// Eject flushes and ejects the volume.
func (w *Workflows) ejectJob(vol string) Job {
	return func(ctx context.Context, emit func(Event)) error {
		if vol == "" {
			return fmt.Errorf("no volume to eject — plug the iPod in, or read the iPod again")
		}
		if err := w.Backend.Eject(ctx, vol, emit); err != nil {
			return err
		}
		emit(Event{Kind: EventLog, Text: "ejected " + vol + " — safe to unplug"})
		return nil
	}
}

// renameJob gives the iPod a new name: the volume label (what the backend
// writes, shortened to what FAT allows) and the friendly name kept in the
// config, which ResultRenamed carries back.
func (w *Workflows) renameJob(vol, serial, name string) Job {
	return func(ctx context.Context, emit func(Event)) error {
		label, err := w.Backend.Rename(ctx, vol, name)
		if err != nil {
			return err
		}
		publish(emit, ResultRenamed{Serial: serial, Name: name, Label: label})
		if name == "" {
			emit(Event{Kind: EventLog, Text: vol + ": the name was cleared"})
		} else {
			emit(Event{Kind: EventLog, Text: fmt.Sprintf(
				"%s: named %q — the computer shows the volume as %s", vol, name, label)})
		}
		return nil
	}
}

// --- the music folder ----------------------------------------------------

// Inspect is librarian.Inspect: one walk of the folder, no network, no
// writes.
func (w *Workflows) inspectJob(src string, discFolders bool) Job {
	src = strings.TrimSpace(src)
	return func(ctx context.Context, emit func(Event)) error {
		if src == "" {
			return fmt.Errorf("no music folder yet — choose one on the Fix tab")
		}
		emit(Event{Kind: EventProgress, Text: "reading the tags in " + src, Pct: -1})
		rep, err := w.Backend.Inspect(ctx, src, discFolders, emit)
		if err != nil {
			return err
		}
		publish(emit, ResultReport{rep})
		return nil
	}
}

// Candidates looks for covers on the internet: the one network step of
// the Fix tab, a job of its own so it can be cancelled.
func (w *Workflows) candidatesJob(rep *librarian.Report) Job {
	return func(ctx context.Context, emit func(Event)) error {
		if rep == nil || len(rep.MissingArt)+len(rep.LowResArt) == 0 {
			return nil
		}
		cands, err := w.Backend.Candidates(ctx, rep, emit)
		if len(cands) > 0 {
			publish(emit, ResultCandidates{cands})
		}
		return err
	}
}

// Fix is Fix all: one confirmation that says what it changes and what
// that costs the next sync, then one job, one journal, one undo.
func (w *Workflows) fixJob(st *State) Job {
	rep := st.Report
	ch := st.Choices()
	summary := st.FixSummary()
	src := st.Source
	return func(ctx context.Context, emit func(Event)) error {
		if rep == nil {
			return fmt.Errorf("scan the music folder first")
		}
		q := &Question{
			Title: "Fix the library?",
			Body:  "in " + src + "\n\n" + summary,
			Note:  "Names, folders and replaced covers can be undone until the next sync; a cover added to an album that had none stays.",
			OK:    "Fix all",
		}
		answer, err := w.ask(ctx, q)
		if err != nil {
			return err
		}
		if !q.Yes(answer) {
			return fmt.Errorf("cancelled before anything was changed")
		}
		res, err := w.Backend.Fix(ctx, rep, ch, emit)
		if res != nil {
			publish(emit, ResultFix{res})
			emit(Event{Kind: EventLog, Text: fmt.Sprintf(
				"fixed: %d renamed, %d moved, %d cover(s) written, %d skipped",
				res.Renamed, res.Moved, res.ArtWritten, res.Skipped)})
			for _, f := range res.Failures {
				emit(Event{Kind: EventLog, Text: "could not finish " + string(f.Album) + ": " + f.Reason})
			}
			if res.Journal != "" {
				emit(Event{Kind: EventLog, Text: "undo journal: " + res.Journal})
			}
		}
		return err
	}
}

// Undo replays the last journal backwards.
func (w *Workflows) undoJob(journal string) Job {
	return func(ctx context.Context, emit func(Event)) error {
		if journal == "" {
			return fmt.Errorf("nothing to undo")
		}
		rep, err := w.Backend.UndoFix(ctx, journal, emit)
		if rep != nil {
			publish(emit, ResultUndo{rep})
			emit(Event{Kind: EventLog, Text: fmt.Sprintf("undone: %d file(s) put back, %d left alone",
				rep.Undone, len(rep.Skipped))})
			for _, sk := range rep.Skipped {
				emit(Event{Kind: EventLog, Text: "left alone: " + sk.Op.To + " — " + sk.Reason})
			}
			emit(Event{Kind: EventLog, Text: "a replaced small cover is put back; a cover added to an " +
				"album that had none is not undone (`core art --remove` takes a picture back out)"})
		}
		return err
	}
}

func (w *Workflows) appUpdateJob(tag string) Job {
	return func(ctx context.Context, emit func(Event)) error {
		q := &Question{
			Title: "Update " + version.Product + "?",
			Body:  "It downloads " + tag + ", replaces this program and the core beside it, and restarts.",
			OK:    "Update",
		}
		answer, err := w.ask(ctx, q)
		if err != nil {
			return err
		}
		if !q.Yes(answer) {
			emit(Event{Kind: EventLog, Text: "app update: cancelled; nothing was downloaded"})
			return nil
		}
		exe, err := w.Backend.UpdateApp(ctx, tag, emit)
		if err != nil {
			return fmt.Errorf("%w — the program was left as it was", err)
		}
		emit(Event{Kind: EventLog, Text: "updated to " + tag + "; restarting"})
		publish(emit, ResultAppUpdated{Tag: tag, Exe: exe})
		return nil
	}
}
