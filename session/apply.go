package session

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BrandonDedolph/core-lib/artfetch"
	"github.com/BrandonDedolph/core-lib/librarian"
	"github.com/BrandonDedolph/core-lib/organizer"
)

// Folding results into the model, and what runs next: the half of a front
// end's frame loop that is not drawing. Both front ends call these on their
// UI goroutine, so a sync that ends in an eject, a refresh that starts the
// first scan and a fix that rescans behave the same in the window and the
// terminal.

// Next names a follow-up job a result or a finished job asks for. The
// front end queues them and starts each when the Runner is free, in order.
type Next int

const (
	NextRefresh Next = iota
	NextInspect
	NextDryRun
	NextEject
	NextLaunchCheck
	// NextSaveConfig asks the front end to write the config (a result
	// changed it: the iPod's name).
	NextSaveConfig
)

// Sequencer is the little memory sequencing needs across jobs.
type Sequencer struct {
	// AutoChecked records that this launch has asked GitHub once by itself.
	AutoChecked bool
	// syncWrote is set by ResultSyncWrote and read once by AfterJob.
	syncWrote bool
}

// Event folds one Event into the model: a result through Apply, anything
// else through State.Apply, then AfterJob. It is the whole of what a front
// end does with the Runner's events, and the order is what makes "eject
// when a sync finishes" safe: a job's results travel ahead of its Done on
// the same channel.
func (q *Sequencer) Event(st *State, cfg *Config, e Event, now time.Time) []Next {
	if e.Kind == EventResult {
		return q.Apply(st, cfg, e.Result, now)
	}
	st.Apply(e)
	return q.AfterJob(st, *cfg, e)
}

// Apply folds one published result into st (and cfg, for the iPod's name).
// It returns the follow-ups it asks for. UI goroutine.
func (q *Sequencer) Apply(st *State, cfg *Config, r any, now time.Time) []Next {
	switch r := r.(type) {
	case ResultDevice:
		st.Device = r.Dev
		st.Ejected = false
		// The label came off the volume; the friendly name is ours.
		st.Device.Name = cfg.NameFor(r.Dev.Serial)
		st.Library = r.Lib
	case ResultRelease:
		st.Release = r.Rel
		st.CheckedAt = now
	case ResultBackups:
		st.Backups = r.Backups
	case ResultApp:
		st.NewerApp, st.NewerAppURL = r.Tag, r.URL
	case ResultAppUpdated:
		st.NewerApp, st.NewerAppURL = "", ""
		st.Relaunch = r.Exe
	case ResultRenamed:
		st.Device.Name, st.Device.Label = r.Name, r.Label
		cfg.SetName(r.Serial, r.Name)
		return []Next{NextSaveConfig}
	case ResultNotice:
		st.Notice, st.NoticeAt = r.Text, now
	case ResultSyncWrote:
		q.syncWrote = true
	case ResultPlan:
		st.Albums = AlbumsFromPlan(r.Plan)
		if r.Synced {
			MarkSynced(st.Albums)
		}
	case ResultReport:
		st.Report, st.Scanned = r.Report, now
		st.CoversApplied, st.CoverTracks = 0, 0
		// A rescan keeps the lookup and the decisions for every album
		// that is still coverless.
		st.LogReport(r.Report)
		st.ArtCands, st.ArtChoices = KeepArt(r.Report, st.ArtCands, st.ArtChoices)
		st.takeLocalCovers(r.Report)
	case ResultCandidates:
		st.ArtCands = r.Cands
		// Accept every match at the default score or better; a weaker
		// one is a question for the person, not a skip.
		for key, dec := range librarian.AcceptAbove(r.Cands, librarian.DefaultMinScore) {
			if dec.Skip {
				continue
			}
			if st.ArtChoices == nil {
				st.ArtChoices = map[librarian.AlbumKey]librarian.Decision{}
			}
			st.ArtChoices[key] = dec
		}
		for _, key := range sortedKeys(r.Cands) {
			if cs := r.Cands[key]; len(cs) > 0 {
				st.Logf("cover art: %s — %.2f %s %s — %s", key, cs[0].Score, cs[0].Provider,
					cs[0].Artist, cs[0].Album)
			}
		}
		st.Logf("cover art: %d album(s) matched, %d accepted at %.2f or better",
			len(r.Cands), len(st.ArtChoices), librarian.DefaultMinScore)
	case ResultFix:
		if r.Res.Journal != "" {
			st.Journal = r.Res.Journal
		}
		if r.Res.Renamed+r.Res.Moved+r.Res.ArtWritten+r.Res.Trashed > 0 {
			st.LibraryChanged = true
		}
		// The report describes a tree that no longer exists.
		return []Next{NextInspect, NextDryRun}
	case ResultUndo:
		st.Journal = ""
		st.CoverNote, st.CoverWarn = "", false
		st.LibraryChanged = false
		return []Next{NextInspect, NextDryRun}
	}
	return nil
}

// AfterJob is the one place a finished job schedules the next read-only
// pass (and the eject a sync may end with). Call it for every Event after
// st.Apply(e). UI goroutine.
func (q *Sequencer) AfterJob(st *State, cfg Config, e Event) []Next {
	if e.Kind != EventDone {
		if e.Kind == EventError {
			q.syncWrote = false
		}
		return nil
	}
	var next []Next
	switch e.Job {
	case JobEject:
		st.Ejected = true
	case JobSync, JobSyncPrune:
		// The free space and the counts are the volume's; a sync just
		// changed both. Eject only after a sync that copied with no error.
		next = append(next, NextRefresh)
		if q.syncWrote && cfg.EjectAfterSync {
			next = append(next, NextEject)
		}
		q.syncWrote = false
	case JobRefresh:
		// The two read-only passes over the music folder first, then
		// once per launch, the update check.
		if st.Source != "" {
			if st.Report == nil {
				next = append(next, NextInspect)
			}
			if len(st.Albums) == 0 && st.Device.Volume != "" {
				next = append(next, NextDryRun)
			}
		}
		if !q.AutoChecked && st.Device.Found && cfg.UpdateCheck != UpdateCheckNever {
			q.AutoChecked = true
			next = append(next, NextLaunchCheck)
		}
	}
	return next
}

// MarkSynced turns a plan that has just run into the grid it leaves
// behind: everything it was going to copy is on the iPod now.
func MarkSynced(albums []Album) {
	for i := range albums {
		albums[i].Copy = 0
		albums[i].Bytes = 0
		albums[i].State = TileOnDevice
		for j := range albums[i].Songs {
			albums[i].Songs[j].State = TileOnDevice
		}
	}
}

// KeepArt filters the candidate and decision maps down to the albums the
// new report still lists as coverless, returning nil maps when nothing
// survives so the tab reads exactly as it does before any lookup.
func KeepArt(rep *librarian.Report, cands map[librarian.AlbumKey][]artfetch.Candidate,
	choices map[librarian.AlbumKey]librarian.Decision) (
	map[librarian.AlbumKey][]artfetch.Candidate, map[librarian.AlbumKey]librarian.Decision) {
	if rep == nil || (len(cands) == 0 && len(choices) == 0) {
		return nil, nil
	}
	live := map[librarian.AlbumKey]bool{}
	for _, a := range rep.MissingArt {
		live[a.Key] = true
	}
	for _, a := range rep.LowResArt {
		live[a.Key] = true
	}
	var kc map[librarian.AlbumKey][]artfetch.Candidate
	for k, v := range cands {
		if live[k] {
			if kc == nil {
				kc = map[librarian.AlbumKey][]artfetch.Candidate{}
			}
			kc[k] = v
		}
	}
	var kd map[librarian.AlbumKey]librarian.Decision
	for k, v := range choices {
		if live[k] {
			if kd == nil {
				kd = map[librarian.AlbumKey]librarian.Decision{}
			}
			kd[k] = v
		}
	}
	return kc, kd
}

// sortedKeys is a map's album keys in order, so the log reads the same
// every run.
func sortedKeys[V any](m map[librarian.AlbumKey]V) []librarian.AlbumKey {
	keys := make([]librarian.AlbumKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// takeLocalCovers offers the cover file already in an album's folder as
// that album's cover, accepted unless the person has decided otherwise:
// no lookup is needed for a picture that is already there.
func (s *State) takeLocalCovers(rep *librarian.Report) {
	for key, cands := range librarian.LocalCandidates(rep) {
		if _, has := s.ArtCands[key]; has {
			continue
		}
		if s.ArtCands == nil {
			s.ArtCands = map[librarian.AlbumKey][]artfetch.Candidate{}
		}
		s.ArtCands[key] = cands
		if _, decided := s.ArtChoices[key]; !decided {
			if s.ArtChoices == nil {
				s.ArtChoices = map[librarian.AlbumKey]librarian.Decision{}
			}
			s.ArtChoices[key] = librarian.Accept(cands[0])
		}
	}
}

// LogReport writes a scan to the log: the counts, then every item.
func (s *State) LogReport(r *librarian.Report) {
	s.Logf("scan: %d albums, %d tracks — %d without a cover, %d misnamed, %d to re-folder, "+
		"%d multi-disc, %d need attention", r.Albums, r.Tracks, len(r.MissingArt),
		len(TrackMoves(r.Misnamed)), len(TrackMoves(FolderMoves(r))), len(DiscMoves(r)),
		len(r.NeedsAttention))
	for _, a := range r.MissingArt {
		s.Logf("  no cover   %s — %s", a.Artist, a.Album)
	}
	for _, a := range r.LowResArt {
		s.Logf("  small art  %s — %s, %s", a.Artist, a.Album, a.Size())
	}
	for _, g := range r.Duplicates {
		s.Logf("  duplicate  %s", g.Why)
	}
	for _, group := range [][]organizer.Move{TrackMoves(r.Misnamed), TrackMoves(FolderMoves(r)), DiscMoves(r)} {
		for _, m := range group {
			s.Logf("  %-9s  %s → %s", m.Reason, RelPath(r.Root, m.From), RelPath(r.Root, m.To))
		}
	}
	for _, a := range r.NeedsAttention {
		s.Logf("  attention  %s — %s", RelPath(r.Root, a.Path), a.Reason)
	}
}

// RelPath is a path relative to root when it is under it, else as it is.
func RelPath(root, p string) string {
	if root == "" {
		return p
	}
	if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return p
}

// ApplyDetect folds one detect poll into the model. It reports whether a
// Refresh should follow (an iPod is there and nothing is running). On an
// unplug everything about the device goes, library included.
func (s *State) ApplyDetect(n DetectNews) (refresh bool) {
	if !n.Found {
		reason := n.Err
		if s.Device.Found {
			reason = "the iPod was unplugged"
		}
		s.Device = Device{Err: reason, Elevated: s.Device.Elevated}
		s.Ejected = false
		s.Library = Library{}
		if reason != "" {
			s.Logf("%s", reason)
		}
		return false
	}
	return !s.Busy()
}
