package library

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestCapsMatchTheFirmware: the three caps are C #defines duplicated into Go
// constants. Past a cap the device drops records silently — no error, no log,
// the songs simply are not in the library — so the host has to know the real
// numbers. This is the test that keeps the copy honest.
func TestCapsMatchTheFirmware(t *testing.T) {
	repo := repoRoot(t)
	// The caps live in core/app/library.h since the firmware's library went
	// private (core-firmware #112); older trees have them in main.c.
	var src []byte
	var where []string
	for _, rel := range []string{"core/app/library.h", "core/kernel/main.c"} {
		f := filepath.Join(repo, filepath.FromSlash(rel))
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		src = append(src, b...)
		src = append(src, '\n')
		where = append(where, f)
	}
	if len(where) == 0 {
		t.Fatalf("neither core/app/library.h nor core/kernel/main.c is in %s", repo)
	}
	for _, c := range []struct {
		define string
		go_    int
	}{
		{"LIB_MAX_SONGS", MaxSongs},
		{"LIB_MAX_ALBUMS", MaxAlbums},
		{"LIB_MAX_GENRES", MaxGenres},
	} {
		re := regexp.MustCompile(`(?m)^#define\s+` + c.define + `\s+(\d+)`)
		m := re.FindSubmatch(src)
		if m == nil {
			t.Errorf("%s is not #defined in %v any more — the cap check is blind", c.define, where)
			continue
		}
		if got := atoi(string(m[1])); got != c.go_ {
			t.Errorf("%s is %d in the firmware, %d here", c.define, got, c.go_)
		}
	}
}
