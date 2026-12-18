// SPDX-License-Identifier: Apache-2.0

package syncer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/BrandonDedolph/core-lib/devicefs"
	"github.com/BrandonDedolph/core-lib/flac"
	"github.com/BrandonDedolph/core-lib/loudness"
)

// ReplayGain on the device.
//
// The firmware levels playback by each FLAC's REPLAYGAIN_TRACK_GAIN (falling
// back to the album gain), capping any boost at the tagged peak so it never
// clips. So every FLAC the sync puts on the device, or finds already there,
// gets tags this package measured itself — whatever the source's tags say.
// Downloads come with placeholder peaks of 1 (which stop the firmware ever
// raising a quiet track) and an "album" gain that is the track gain copied;
// measuring everything one way is what makes one album play as loud as the
// next.
//
// The rules:
//
//   - The source is never written. The tags go into the device's copy only;
//     the source may be a download still seeding, or someone's library.
//   - Measured from the source, never by reading the device: the iPod's disk
//     mode is slow and, under a long run of reads, stops answering.
//   - Written in place in the copy's metadata padding, never by rewriting the
//     file: the copy keeps the source's size, and its own modification time
//     is put back, so the next sync still sees it as unchanged and does not
//     send it again. A file with no padding to spare keeps its old tags, and
//     the sync says so.
//   - Only what differs is written: a re-sync of a measured library writes
//     nothing.
//   - MP3s are left alone; the firmware does not read their ReplayGain.

const (
	tagTrackGain = "REPLAYGAIN_TRACK_GAIN"
	tagTrackPeak = "REPLAYGAIN_TRACK_PEAK"
	tagAlbumGain = "REPLAYGAIN_ALBUM_GAIN"
	tagAlbumPeak = "REPLAYGAIN_ALBUM_PEAK"
)

func isReplayGainKey(k string) bool { return strings.HasPrefix(strings.ToLower(k), "replaygain_") }

func gainText(db float64) string { return fmt.Sprintf("%+.2f dB", db) }
func peakText(p float64) string  { return fmt.Sprintf("%.6f", p) }

// rgResult is what one album's pass did.
type rgResult struct {
	tagged, kept int
	warnings     []string
}

// replayGainAlbum measures the album's FLACs from their sources and writes
// the tags into the device copies that do not already carry them.
func replayGainAlbum(ops []FileOp, cache *loudness.Cache, workers int) rgResult {
	var res rgResult
	type track struct {
		op FileOp
		m  loudness.Measurement
	}
	var todo []track
	for _, op := range ops {
		if strings.EqualFold(filepath.Ext(op.Dst), ".flac") {
			todo = append(todo, track{op: op})
		}
	}
	// Measuring is decoding: CPU-bound when the sources are on this
	// computer, so the album's tracks are measured side by side. Reading
	// the device is another matter (TagDevice passes 1): parallel reads
	// over USB are the load disk mode does not survive.
	errs := make([]error, len(todo))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < max(1, min(workers, len(todo))); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				src := todo[i].op.Src
				if todo[i].op.Source != "" {
					src = todo[i].op.Source
				}
				todo[i].m, errs[i] = cache.Measure(src)
			}
		}()
	}
	for i := range todo {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	var tracks []track
	for i, t := range todo {
		if errs[i] != nil {
			res.warnings = append(res.warnings, fmt.Sprintf("%s: ReplayGain not measured (%v)", t.op.Device, errs[i]))
			continue
		}
		tracks = append(tracks, t)
	}
	if len(tracks) == 0 {
		return res
	}
	ms := make([]loudness.Measurement, len(tracks))
	for i, t := range tracks {
		ms[i] = t.m
	}
	album := loudness.Integrated(ms...)
	albumGain, albumPeak := gainText(loudness.Gain(album)), peakText(loudness.Peak(ms...))

	noRoom := 0
	for _, t := range tracks {
		want := map[string]string{
			tagTrackGain: gainText(loudness.Gain(loudness.Integrated(t.m))),
			tagTrackPeak: peakText(t.m.Peak),
			tagAlbumGain: albumGain,
			tagAlbumPeak: albumPeak,
		}
		have, err := flac.ReadComments(t.op.Dst)
		if err != nil {
			res.warnings = append(res.warnings, fmt.Sprintf("%s: ReplayGain not written (%v)", t.op.Device, err))
			continue
		}
		if sameTags(have, want) {
			res.kept++
			continue
		}
		st, err := os.Stat(t.op.Dst)
		if err != nil {
			res.warnings = append(res.warnings, fmt.Sprintf("%s: ReplayGain not written (%v)", t.op.Device, err))
			continue
		}
		err = flac.WriteTags(t.op.Dst, want, nil, flac.Options{InPlaceOnly: true})
		switch {
		case errors.Is(err, flac.ErrNoRoom):
			noRoom++
			continue
		case err != nil:
			res.warnings = append(res.warnings, fmt.Sprintf("%s: ReplayGain not written (%v)", t.op.Device, err))
			continue
		}
		// The edit is in place, so the size is the source's; put the copy's
		// own time back so the next plan still finds it unchanged.
		if err := os.Chtimes(t.op.Dst, st.ModTime(), st.ModTime()); err != nil {
			res.warnings = append(res.warnings, fmt.Sprintf("%s: ReplayGain written, but its time was not restored (%v); the next sync will copy it again", t.op.Device, err))
		}
		res.tagged++
	}
	if noRoom > 0 {
		// One line for the album, not one per song: a whole album ripped
		// without padding would otherwise bury every other warning.
		res.warnings = append(res.warnings, fmt.Sprintf(
			"%s: %d song(s) have no spare room in their metadata for ReplayGain tags, so they keep the ones they have",
			tracks[0].op.Album, noRoom))
	}
	return res
}

// sameTags reports whether the file already holds exactly the wanted values,
// one each.
func sameTags(have map[string][]string, want map[string]string) bool {
	for k, v := range want {
		got := have[strings.ToLower(k)]
		if len(got) != 1 || strings.TrimSpace(got[0]) != v {
			return false
		}
	}
	return true
}

// DeviceReplayGain is what TagDevice did.
type DeviceReplayGain struct {
	Albums, Tagged, Kept int
	Warnings             []string
}

// TagDevice measures the FLACs already on the device and writes their
// ReplayGain tags in place, album by album: for songs whose source is not on
// this computer, so no sync will measure them. It reads every song from the
// device, so it is slow (USB 2, and the cap disk mode needs); the cache is
// keyed by the device's own files, and since the tags are written in place
// with the time put back, a second run — or a run after an interruption —
// measures only what it has not measured yet. progress, when set, gets the
// album's folder name, its number and the album count.
func TagDevice(ctx context.Context, dst string, cache *loudness.Cache, progress func(album string, n, of int)) (DeviceReplayGain, error) {
	var rep DeviceReplayGain
	music := filepath.Join(dst, devicefs.MusicDir)
	ents, err := os.ReadDir(music)
	if err != nil {
		return rep, err
	}
	var albums []string
	for _, e := range ents {
		if e.IsDir() && !strings.EqualFold(e.Name(), devicefs.PlaylistDir) {
			albums = append(albums, e.Name())
		}
	}
	for i, a := range albums {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if progress != nil {
			progress(a, i+1, len(albums))
		}
		dir := filepath.Join(music, a)
		files, err := os.ReadDir(dir)
		if err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %v", a, err))
			continue
		}
		var ops []FileOp
		for _, f := range files {
			if f.Type().IsRegular() && strings.EqualFold(filepath.Ext(f.Name()), ".flac") {
				p := filepath.Join(dir, f.Name())
				ops = append(ops, FileOp{Src: p, Dst: p, Album: a,
					Device: devicefs.MusicDir + "/" + a + "/" + f.Name()})
			}
		}
		if len(ops) == 0 {
			continue
		}
		res := replayGainAlbum(ops, cache, 1)
		rep.Albums++
		rep.Tagged += res.tagged
		rep.Kept += res.kept
		rep.Warnings = append(rep.Warnings, res.warnings...)
		// Each album is saved as it finishes: an iPod that stops answering
		// halfway costs one album's measuring, not the night's.
		if err := cache.Save(); err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("loudness cache not saved: %v", err))
		}
	}
	return rep, nil
}
