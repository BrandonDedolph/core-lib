// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BrandonDedolph/core-lib/flac"
)

// core replaygain tags what is already on a volume, in place, and a second
// run finds it all right.
func TestReplayGainCommand(t *testing.T) {
	vol := t.TempDir()
	dir := filepath.Join(vol, "Music", "Artist - Album")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "01. Song.flac")
	raw := flac.BuildToneFile(flac.StreamInfo{SampleRate: 44100, Channels: 2, BitsPerSample: 16, TotalSamples: 44100 * 3},
		map[string]string{"TITLE": "Song", "REPLAYGAIN_TRACK_GAIN": "-6.6 dB", "REPLAYGAIN_TRACK_PEAK": "1"}, 4096, -10)
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := runCore(t, "replaygain", "--dst", vol)
	if err != nil || !strings.Contains(out, "1 song(s) tagged") {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	tags, _ := flac.ReadTagValues(p)
	if g := tags["replaygain_track_gain"]; len(g) != 1 || !strings.HasPrefix(g[0], "-4.0") && !strings.HasPrefix(g[0], "-3.99") {
		t.Errorf("track gain %q, want about -4 dB", g)
	}
	if st, _ := os.Stat(p); st.Size() != int64(len(raw)) {
		t.Errorf("size %d, want %d (in place)", st.Size(), len(raw))
	}
	out, _, err = runCore(t, "replaygain", "--dst", vol)
	if err != nil || !strings.Contains(out, "0 song(s) tagged, 1 already right") {
		t.Errorf("second run: %v\n%s", err, out)
	}
}
