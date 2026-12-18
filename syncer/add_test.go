package syncer

import (
	"context"
	"errors"
	"fmt"
	"github.com/BrandonDedolph/core-lib/flac"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/BrandonDedolph/core-lib/cidx"
	"github.com/BrandonDedolph/core-lib/devicefs"
)

// download is a new album as it comes off the internet: a folder that is
// not named "Album - Artist", tags that are.
func download(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Green (2024) [FLAC]")
	writeTrack(t, dir, "01 Delta.flac", map[string]string{
		"title": "Delta", "artist": "Artist C", "albumartist": "Artist C", "album": "Green",
		"tracknumber": "1", "genre": "Jazz",
	}, coverPNG(t))
	writeTrack(t, dir, "02 Echo.flac", map[string]string{
		"title": "Echo", "artist": "Artist C", "album": "Green", "tracknumber": "2", "genre": "Jazz",
	}, nil)
	return dir
}

func readIndex(t *testing.T, dst string) []cidx.Record {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dst, devicefs.MusicDir, devicefs.IndexName))
	if err != nil {
		t.Fatal(err)
	}
	recs, err := cidx.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func titles(recs []cidx.Record) string {
	var s []string
	for _, r := range recs {
		s = append(s, r.Title)
	}
	sort.Strings(s)
	return strings.Join(s, ",")
}

func addOpts(dst string, folders ...string) Options {
	return Options{Add: true, Dst: dst, Folders: folders}
}

// The whole point: adding new music keeps every album the iPod already
// lists, record for record, and touches none of their files.
func TestAddKeepsWhatIsThere(t *testing.T) {
	dst := t.TempDir()
	syncOnce(t, opts(srcTree(t), dst))
	before := readIndex(t, dst)
	music := filepath.Join(dst, devicefs.MusicDir)
	oldBlue := snapshot(t, filepath.Join(music, "Artist A - Blue"))

	p, _ := syncOnce(t, addOpts(dst, download(t)))
	if p.Kept != 2 {
		t.Errorf("Kept = %d, want the 2 albums already there", p.Kept)
	}
	if len(p.Prune) != 0 {
		t.Errorf("an add listed %d things for removal", len(p.Prune))
	}
	after := readIndex(t, dst)
	if got, want := titles(after), "Alpha,Beta,Delta,Echo,Gamma"; got != want {
		t.Fatalf("index titles = %s, want %s", got, want)
	}
	// The kept records are the old ones, exactly.
	old := map[string]cidx.Record{}
	for _, r := range before {
		old[r.Title] = r
	}
	for _, r := range after {
		if o, ok := old[r.Title]; ok && o != r {
			t.Errorf("record %q changed:\n was %+v\n now %+v", r.Title, o, r)
		}
	}
	if !sameSnapshot(oldBlue, snapshot(t, filepath.Join(music, "Artist A - Blue"))) {
		t.Error("adding touched an album that was already there")
	}
	// The download landed in the folder its tags name (file names follow
	// the source's, as in any sync; the iPod lists the tagged titles).
	got, _ := filepath.Glob(filepath.Join(music, "Artist C - Green", "*.flac"))
	if len(got) != 2 {
		t.Errorf("Artist C - Green holds %d tracks, want 2", len(got))
	}
}

// What a plain sync of a folder holding only new music does — the trap
// Add exists for: the other albums stay as files but leave the index.
func TestPlainSyncOfNewMusicAloneDropsTheRest(t *testing.T) {
	dst := t.TempDir()
	syncOnce(t, opts(srcTree(t), dst))
	only := t.TempDir()
	writeTrack(t, filepath.Join(only, "Green - Artist C"), "Delta.flac",
		map[string]string{"title": "Delta", "artist": "Artist C", "album": "Green", "tracknumber": "1"}, nil)
	p, _ := syncOnce(t, opts(only, dst))
	if got := titles(readIndex(t, dst)); got != "Delta" {
		t.Fatalf("index = %s; this test documents that a plain sync rebuilds from its source alone", got)
	}
	if len(p.Prune) == 0 {
		t.Error("the plan did not list the albums that dropped out")
	}
	var text strings.Builder
	writePruneList(&text, p, true)
	if !strings.Contains(text.String(), "no longer list them") {
		t.Errorf("the preview does not say the iPod stops listing them:\n%s", text.String())
	}
}

// Adding an album that is already there replaces its records rather than
// listing it twice.
func TestAddTheSameAlbumAgain(t *testing.T) {
	dst := t.TempDir()
	syncOnce(t, opts(srcTree(t), dst))
	dl := download(t)
	syncOnce(t, addOpts(dst, dl))
	p, rep := syncOnce(t, addOpts(dst, dl))
	if got, want := titles(readIndex(t, dst)), "Alpha,Beta,Delta,Echo,Gamma"; got != want {
		t.Errorf("after a second add: %s, want %s", got, want)
	}
	if len(p.Copy) != 0 || rep.Copied != 0 {
		t.Errorf("the second add copied %d files again", len(p.Copy))
	}
}

func TestAddToAFreshIPod(t *testing.T) {
	dst := t.TempDir()
	p, _ := syncOnce(t, addOpts(dst, download(t)))
	if p.Kept != 0 || titles(readIndex(t, dst)) != "Delta,Echo" {
		t.Errorf("Kept %d, index %s", p.Kept, titles(readIndex(t, dst)))
	}
}

// Music on the iPod with no index: the firmware lists it by scanning
// files, so an index of only the new albums would hide the rest.
func TestAddRefusesWithoutAnIndex(t *testing.T) {
	dst := t.TempDir()
	syncOnce(t, opts(srcTree(t), dst))
	if err := os.Remove(filepath.Join(dst, devicefs.MusicDir, devicefs.IndexName)); err != nil {
		t.Fatal(err)
	}
	o := addOpts(dst, download(t))
	scan, err := ScanSource(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MakePlan(o, scan); !errors.Is(err, ErrAddNoIndex) {
		t.Fatalf("MakePlan = %v, want ErrAddNoIndex", err)
	}
}

func TestAddNeverPrunes(t *testing.T) {
	dst := t.TempDir()
	o := addOpts(dst, download(t))
	o.Prune, o.Yes = true, true
	if _, err := ScanSource(o); !errors.Is(err, ErrAddPrune) {
		t.Errorf("ScanSource with Prune = %v", err)
	}
	if _, err := Execute(context.Background(), &Plan{}, o); !errors.Is(err, ErrAddPrune) {
		t.Errorf("Execute with Prune = %v", err)
	}
}

// A folder of albums, a named album folder, and a folder with nothing an
// album can be named from.
func TestAddFolderShapes(t *testing.T) {
	dst := t.TempDir()
	parent := t.TempDir()
	// Tagged, in a folder named "Artist - Album": the TAGS name it. Read
	// as this library's "Album - Artist", the folder would have made
	// "Continuum (2006)" the artist (what happened on a real iPod).
	writeTrack(t, filepath.Join(parent, "Artist D - Violet (2006)"), "01 Foxtrot.flac",
		map[string]string{"title": "Foxtrot", "tracknumber": "1", "artist": "Artist D", "album": "Violet (2006)"}, nil)
	// No tags: left out, whatever the folder says.
	writeTrack(t, filepath.Join(parent, "Artist E - Plum"), "track1.flac", map[string]string{"title": "x"}, nil)
	writeTrack(t, filepath.Join(parent, "untagged rip"), "track1.flac", map[string]string{}, nil)
	o := addOpts(dst, parent, download(t))
	scan, err := ScanSource(o)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range scan.Albums {
		names = append(names, a.DeviceFolder)
	}
	sort.Strings(names)
	if got := strings.Join(names, " | "); got != "Artist C - Green | Artist D - Violet (2006)" {
		t.Errorf("albums = %s", got)
	}
	for _, d := range []string{"untagged rip", "Artist E - Plum"} {
		if !anyContains(scan.Skipped, d) {
			t.Errorf("%s was not reported as left out: %v", d, scan.Skipped)
		}
	}
}

// Songs the firmware cannot play (it clocks 22.05–48 kHz only) are left
// out of an add, album and all, with the reason; a mirror sync warns.
func TestAddLeavesOutWhatTheIPodCannotPlay(t *testing.T) {
	dst := t.TempDir()
	hi := filepath.Join(t.TempDir(), "John Mayer - Continuum (2006)")
	for i, rate := range []uint32{96000, 96000} {
		p := filepath.Join(hi, fmt.Sprintf("%02d Song.flac", i+1))
		os.MkdirAll(hi, 0o755)
		os.WriteFile(p, flac.BuildFile(flac.StreamInfo{SampleRate: rate, Channels: 2, BitsPerSample: 24, TotalSamples: 96000},
			map[string]string{"title": "Song", "artist": "John Mayer", "album": "Continuum (2006)", "tracknumber": fmt.Sprint(i + 1)}, nil), 0o644)
	}
	scan, err := ScanSource(addOpts(dst, hi, download(t)))
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Albums) != 1 || scan.Albums[0].DeviceFolder != "Artist C - Green" {
		t.Errorf("albums: %+v", scan.Albums)
	}
	if !anyContains(scan.Skipped, "2 of 2 songs are 96 kHz") {
		t.Errorf("the 96 kHz album was not left out with its reason: %v", scan.Skipped)
	}

	// The same folder in a mirror: copied as it is, with a warning.
	src := t.TempDir()
	lib := filepath.Join(src, "Continuum (2006) - John Mayer")
	os.MkdirAll(lib, 0o755)
	os.WriteFile(filepath.Join(lib, "01 Song.flac"), flac.BuildFile(flac.StreamInfo{SampleRate: 88200, Channels: 2, BitsPerSample: 24, TotalSamples: 88200},
		map[string]string{"title": "Song", "tracknumber": "1"}, nil), 0o644)
	ms, err := ScanSource(opts(src, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if len(ms.Albums) != 1 || !anyContains(ms.Warnings, "88.2 kHz") {
		t.Errorf("mirror: %d albums, warnings %v", len(ms.Albums), ms.Warnings)
	}
}

// A picked folder on the iPod itself is refused.
func TestAddRefusesAFolderOnTheIPod(t *testing.T) {
	dst := t.TempDir()
	on := filepath.Join(dst, devicefs.MusicDir, "Artist A - Blue")
	writeTrack(t, on, "x.flac", map[string]string{"title": "x"}, nil)
	if err := CheckPaths(addOpts(dst, on)); err == nil {
		t.Error("a folder on the iPod was accepted")
	}
}

// An Add leaves the playlists on the iPod alone, even when told where
// playlists are: resolving one against only the new albums would empty it.
func TestAddLeavesPlaylistsAlone(t *testing.T) {
	src := srcTree(t)
	dst := t.TempDir()
	syncOnce(t, opts(src, dst))
	mix := filepath.Join(dst, devicefs.MusicDir, devicefs.PlaylistDir, "mix.m3u8")
	before, err := os.ReadFile(mix)
	if err != nil {
		t.Fatal(err)
	}
	o := addOpts(dst, download(t))
	o.Playlists = filepath.Join(src, devicefs.PlaylistDir)
	p, _ := syncOnce(t, o)
	if len(p.Playlists) != 0 {
		t.Errorf("an add planned %d playlists", len(p.Playlists))
	}
	if after, _ := os.ReadFile(mix); string(after) != string(before) {
		t.Errorf("an add rewrote a playlist:\nwas %q\nnow %q", before, after)
	}
}

// Each copied file is announced before it is copied, with the bytes done
// so far of the whole copy: a front end can show progress inside an album.
func TestFileEventsCountTheCopy(t *testing.T) {
	o := opts(srcTree(t), t.TempDir())
	var files []Event
	o.Progress = func(e Event) {
		if e.Kind == EventFile {
			files = append(files, e)
		}
	}
	p, _ := syncOnce(t, o)
	if len(files) != len(p.Copy) || len(files) == 0 {
		t.Fatalf("%d file events for %d copies", len(files), len(p.Copy))
	}
	var prev int64 = -1
	for _, e := range files {
		if e.Of != p.CopyBytes || e.Done <= prev || e.Done >= e.Of || e.File == "" || e.Album == "" {
			t.Errorf("bad file event %+v (copy is %d bytes)", e, p.CopyBytes)
		}
		prev = e.Done
	}
}
