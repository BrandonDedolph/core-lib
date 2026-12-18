// SPDX-License-Identifier: Apache-2.0

package syncer

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BrandonDedolph/core-lib/flac"
	"github.com/BrandonDedolph/core-lib/loudness"
)

// toneTrack lays down a FLAC holding five seconds of a 1 kHz sine at dbfs,
// with padding bytes of PADDING (0: none, so no tag fits in place).
func toneTrack(t *testing.T, dir, name string, tags map[string]string, dbfs float64, padding int) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := flac.BuildToneFile(flac.StreamInfo{SampleRate: 44100, Channels: 2, BitsPerSample: 16, TotalSamples: 44100 * 5},
		tags, padding, dbfs)
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// toneTree is one album: a loud track and a quiet one, the way downloads come
// — tagged with placeholder ReplayGain (peak 1, the "album" gain a copy of
// the track gain), and padded.
func toneTree(t *testing.T, padding int) string {
	t.Helper()
	src := t.TempDir()
	dir := filepath.Join(src, "Tones - Artist T")
	for i, tr := range []struct {
		name string
		db   float64
	}{{"Loud.flac", -10}, {"Quiet.flac", -20}} {
		toneTrack(t, dir, tr.name, map[string]string{
			"title": strings.TrimSuffix(tr.name, ".flac"), "artist": "Artist T", "album": "Tones",
			"tracknumber":           fmt.Sprint(i + 1),
			"REPLAYGAIN_TRACK_GAIN": "-6.6 dB", "REPLAYGAIN_TRACK_PEAK": "1",
			"REPLAYGAIN_ALBUM_GAIN": "-6.6 dB", "REPLAYGAIN_ALBUM_PEAK": "1",
		}, tr.db, padding)
	}
	return src
}

func readAll(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, rel := range walkFiles(t, root) {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		out[rel] = b
	}
	return out
}

// dB reads a gain tag ("-4.01 dB").
func dB(t *testing.T, s string) float64 {
	t.Helper()
	var v float64
	if _, err := fmt.Sscanf(s, "%f dB", &v); err != nil {
		t.Fatalf("gain %q: %v", s, err)
	}
	return v
}

func rgTags(t *testing.T, path string) map[string]string {
	t.Helper()
	v, err := flac.ReadTagValues(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for k, vs := range v {
		if strings.HasPrefix(k, "replaygain_") {
			out[k] = strings.Join(vs, "|")
		}
	}
	return out
}

// The sync measures every FLAC from its source and writes its own tags into
// the device's copy: the real track gains, the real peaks, and an album gain
// measured over the album. The source is not touched; the copy keeps the
// source's size; a second sync copies nothing and writes nothing.
func TestReplayGainIsMeasuredIntoTheCopy(t *testing.T) {
	src, dst := toneTree(t, 4096), t.TempDir()
	before := readAll(t, src)
	cache := loudness.OpenCache(filepath.Join(t.TempDir(), "loudness.json"))
	o := opts(src, dst)
	o.Loudness = cache

	_, rep := syncOnce(t, o)
	if rep.ReplayGainTagged != 2 || rep.ReplayGainKept != 0 {
		t.Fatalf("ReplayGain tagged %d kept %d, want 2/0 (warnings %v)", rep.ReplayGainTagged, rep.ReplayGainKept, rep.Warnings)
	}

	dev := filepath.Join(dst, "Music", "Artist T - Tones")
	// A -10 dBFS sine is -10 LUFS: -14 is 4 dB down. -20 dBFS is 6 dB up,
	// and its peak (0.1) leaves the firmware room to apply it. The album is
	// both tracks' blocks together: the quiet one is exactly 10 LU down, so
	// the relative gate keeps it, and the album reads 10*log10((1+0.1)/2)
	// = -2.60 LU below the loud track: a gain of -1.40 dB.
	wantGain := map[string]float64{"01. Loud.flac": -4, "02. Quiet.flac": 6}
	wantPeak := map[string]string{"01. Loud.flac": "0.316", "02. Quiet.flac": "0.100"}
	for name, g := range wantGain {
		tags := rgTags(t, filepath.Join(dev, name))
		if got := dB(t, tags["replaygain_track_gain"]); got < g-0.02 || got > g+0.02 {
			t.Errorf("%s track gain %q, want %+.2f dB ±0.02", name, tags["replaygain_track_gain"], g)
		}
		if !strings.HasPrefix(tags["replaygain_track_peak"], wantPeak[name]) {
			t.Errorf("%s track peak %q, want %s…", name, tags["replaygain_track_peak"], wantPeak[name])
		}
		if got := dB(t, tags["replaygain_album_gain"]); got < -1.42 || got > -1.38 ||
			!strings.HasPrefix(tags["replaygain_album_peak"], "0.316") {
			t.Errorf("%s album %q / %q, want -1.40 dB / 0.316…", name, tags["replaygain_album_gain"], tags["replaygain_album_peak"])
		}
	}

	if after := readAll(t, src); len(after) != len(before) {
		t.Fatal("the source tree changed shape")
	} else {
		for k, b := range before {
			if !bytes.Equal(b, after[k]) {
				t.Errorf("source %s was modified", k)
			}
		}
	}
	for _, name := range []string{"Loud.flac", "Quiet.flac"} {
		si, _ := os.Stat(filepath.Join(src, "Tones - Artist T", name))
		di, _ := os.Stat(filepath.Join(dev, fmt.Sprintf("%02d. %s", map[string]int{"Loud.flac": 1, "Quiet.flac": 2}[name], name)))
		if si.Size() != di.Size() {
			t.Errorf("%s: copy is %d bytes, source %d; the next sync would send it again", name, di.Size(), si.Size())
		}
	}

	p2, rep2 := syncOnce(t, o)
	if len(p2.Copy) != 0 {
		t.Errorf("second plan copies %d file(s), want 0: %+v", len(p2.Copy), p2.Copy)
	}
	if rep2.ReplayGainTagged != 0 || rep2.ReplayGainKept != 2 {
		t.Errorf("second sync: ReplayGain tagged %d kept %d, want 0/2", rep2.ReplayGainTagged, rep2.ReplayGainKept)
	}

	// --verify sees the tagged copy as the source's file.
	o.Verify = true
	if p3 := planFor(t, o); len(p3.Copy) != 0 {
		t.Errorf("--verify plan copies %d file(s) the sync only tagged: %+v", len(p3.Copy), p3.Copy)
	}
}

// A song already on the device with the wrong tags is fixed in place, and
// keeps its time, so it still reads as unchanged.
func TestReplayGainFixesWhatIsOnTheDevice(t *testing.T) {
	src, dst := toneTree(t, 4096), t.TempDir()
	o := opts(src, dst)
	o.NoReplayGain = true
	syncOnce(t, o) // the device gets the downloads' placeholder tags

	dev := filepath.Join(dst, "Music", "Artist T - Tones", "01. Loud.flac")
	if g := rgTags(t, dev)["replaygain_track_peak"]; g != "1" {
		t.Fatalf("--no-replaygain: peak %q, want the source's \"1\"", g)
	}
	st, _ := os.Stat(dev)

	o.NoReplayGain = false
	p, rep := syncOnce(t, o)
	if len(p.Copy) != 0 {
		t.Fatalf("plan copies %d file(s); the fix is in place, not a copy", len(p.Copy))
	}
	if rep.ReplayGainTagged != 2 {
		t.Fatalf("tagged %d, want 2 (warnings %v)", rep.ReplayGainTagged, rep.Warnings)
	}
	if g := dB(t, rgTags(t, dev)["replaygain_track_gain"]); g < -4.02 || g > -3.98 {
		t.Errorf("track gain %+.2f, want -4.00 dB", g)
	}
	st2, _ := os.Stat(dev)
	if !st2.ModTime().Equal(st.ModTime()) || st2.Size() != st.Size() {
		t.Errorf("the fix changed size or time: %d %v -> %d %v", st.Size(), st.ModTime(), st2.Size(), st2.ModTime())
	}
	if p := planFor(t, o); len(p.Copy) != 0 {
		t.Errorf("after the fix the plan copies %d file(s)", len(p.Copy))
	}
}

// With no padding there is no room to write in place. The copy keeps the
// source's tags and size, and the sync says so once for the album.
func TestReplayGainWithNoRoomWarnsOnce(t *testing.T) {
	src, dst := toneTree(t, 0), t.TempDir()
	_, rep := syncOnce(t, opts(src, dst))
	if rep.ReplayGainTagged != 0 {
		t.Errorf("tagged %d with no room", rep.ReplayGainTagged)
	}
	var hits []string
	for _, w := range rep.Warnings {
		if strings.Contains(w, "no spare room") {
			hits = append(hits, w)
		}
	}
	if len(hits) != 1 || !strings.Contains(hits[0], "2 song(s)") {
		t.Errorf("warnings %q, want one line naming 2 songs", hits)
	}
	if p := planFor(t, opts(src, dst)); len(p.Copy) != 0 {
		t.Errorf("the next plan copies %d file(s)", len(p.Copy))
	}
}

// The cache answers for a file that has not changed and measures again one
// that has.
func TestLoudnessCache(t *testing.T) {
	dir := t.TempDir()
	path := toneTrack(t, dir, "a.flac", nil, -10, 0)
	cache := loudness.OpenCache(filepath.Join(dir, "cache.json"))
	m1, err := cache.Measure(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Save(); err != nil {
		t.Fatal(err)
	}
	// Replace the file with a quieter one; same size, so only the time
	// tells them apart.
	toneTrack(t, dir, "a.flac", nil, -20, 0)
	later := time.Now().Add(time.Minute)
	os.Chtimes(path, later, later)
	again := loudness.OpenCache(filepath.Join(dir, "cache.json"))
	m2, err := again.Measure(path)
	if err != nil {
		t.Fatal(err)
	}
	if l1, l2 := loudness.Integrated(m1), loudness.Integrated(m2); l2 > l1-9 {
		t.Errorf("changed file read %.1f LUFS after %.1f: the cache answered for it", l2, l1)
	}
}

func TestEventsSayMeasuring(t *testing.T) {
	src, dst := toneTree(t, 4096), t.TempDir()
	o := opts(src, dst)
	var got []string
	o.Progress = func(e Event) {
		if e.Kind == EventLoudness {
			got = append(got, e.Album)
		}
	}
	if _, err := Execute(context.Background(), planFor(t, o), o); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "Artist T - Tones" {
		t.Errorf("loudness events %q, want one for the album", got)
	}
}
