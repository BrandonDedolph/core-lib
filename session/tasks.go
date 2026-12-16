package session

import (
	"strings"

	"github.com/BrandonDedolph/core-lib/librarian"
)

// The Tasks: each job with its kind and its precondition. A front end
// starts t.Run as t.Kind when t.Run is non-nil, and may log t.Reason
// otherwise. These are the names a front end calls; the jobs themselves are
// in workflows.go.

func (w *Workflows) Refresh() Task { return Task{Kind: JobRefresh, Run: w.refreshJob()} }

// Check asks for the latest firmware; withApp also asks whether a newer
// release of the running program is out.
func (w *Workflows) Check(withApp bool) Task {
	return Task{Kind: JobCheck, Run: w.checkJob(withApp)}
}

// DryRun plans a sync, for the album list. Nothing is written.
func (w *Workflows) DryRun(in SyncInput) Task { return Task{Kind: JobDryRun, Run: w.dryRunJob(in)} }

// SyncPreview is the sync a person starts: the plan, the question, then
// the sync.
func (w *Workflows) SyncPreview(in SyncInput) Task {
	return Task{Kind: JobSync, Run: w.syncPreviewJob(in, nil)}
}

// Repair is a sync, through the same preview, for the library problems a
// sync fixes.
func (w *Workflows) Repair(in SyncInput, lib Library) Task {
	j := w.repairJob(in, lib)
	if j == nil {
		return None("repair: nothing a sync fixes is wrong")
	}
	return Task{Kind: JobSync, Run: j}
}

// SyncAndRemove is the sync that also deletes what the folder lacks.
func (w *Workflows) SyncAndRemove(in SyncInput) Task {
	return Task{Kind: JobSyncPrune, Run: w.syncAndRemoveJob(in)}
}

// Update writes the latest release behind the gate.
func (w *Workflows) Update(g WriteGate, rel Release) Task {
	return Task{Kind: JobUpdate, Run: w.updateJob(g, rel)}
}

// Flash writes an image file behind the gate.
func (w *Workflows) Flash(g WriteGate, file string) Task {
	return Task{Kind: JobFlash, Run: w.flashJob(g, file)}
}

// Install puts Core on an iPod running Apple's firmware.
func (w *Workflows) Install(g WriteGate, rel Release, file string) Task {
	return Task{Kind: JobInstall, Run: w.installJob(g, rel, file)}
}

// Backup saves the firmware partition.
func (w *Workflows) Backup(serial string) Task {
	return Task{Kind: JobBackup, Run: w.backupJob(serial)}
}

// Eject flushes and ejects the volume.
func (w *Workflows) Eject(vol string) Task { return Task{Kind: JobEject, Run: w.ejectJob(vol)} }

// Rename names the iPod.
func (w *Workflows) Rename(vol, serial, name string) Task {
	if vol == "" {
		return None("rename: no iPod volume yet — plug the iPod in (disk mode: Select+Play)")
	}
	return Task{Kind: JobRename, Run: w.renameJob(vol, serial, name)}
}

// Inspect scans the music folder.
func (w *Workflows) Inspect(src string, discFolders bool) Task {
	if strings.TrimSpace(src) == "" {
		return None("scan: no music folder yet — choose one on the Fix tab")
	}
	return Task{Kind: JobInspect, Run: w.inspectJob(src, discFolders)}
}

// Candidates looks for covers on the internet for the albums that lack one
// or have a small one.
func (w *Workflows) Candidates(rep *librarian.Report) Task {
	if rep == nil || len(rep.MissingArt)+len(rep.LowResArt) == 0 {
		return None("")
	}
	return Task{Kind: JobArt, Run: w.candidatesJob(rep)}
}

// Fix is Fix all, for the last scan.
func (w *Workflows) Fix(st *State) Task {
	if st.Report == nil {
		return None("")
	}
	return Task{Kind: JobFix, Run: w.fixJob(st)}
}

// Undo takes back the last fix.
func (w *Workflows) Undo(journal string) Task {
	if journal == "" {
		return None("")
	}
	return Task{Kind: JobUndoFix, Run: w.undoJob(journal)}
}

// UpdateApp replaces the running program, and the core beside it, with the
// release tag: one question, then download, verify and swap. It does not
// restart: the result names the new file and the front end starts it in
// whatever way leaves its window or terminal tidy.
func (w *Workflows) UpdateApp(tag string) Task {
	if tag == "" {
		return None("no newer release to update to")
	}
	return Task{Kind: JobAppUpdate, Run: w.appUpdateJob(tag)}
}
