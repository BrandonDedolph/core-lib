package syncer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BrandonDedolph/core-lib/cidx"
	"github.com/BrandonDedolph/core-lib/devicefs"
	"github.com/BrandonDedolph/core-lib/library"
)

// ErrAddNoIndex: Add needs the index already on the iPod. Without one the
// firmware lists the music by reading every file's tags, so an index that
// named only the added albums would hide everything else.
var ErrAddNoIndex = errors.New("syncer: the iPod has no readable library index to add to")

// keptRecords is what an Add keeps of the index already on the device:
// every record, byte for byte as the iPod has been reading it, except those
// of an album one of the picked folders replaces (the same device folder,
// by its name hash — the hash the firmware itself binds by). albums is how
// many albums that leaves.
//
// The index rather than a rescan of Music/: the records are exactly what
// the iPod lists now, under the names on disk, with the display names and
// genres the last full sync chose. A rescan would re-derive all of that and
// could get it differently.
func keptRecords(musicDir string, scan *library.Scan) (recs []cidx.Record, albums int, err error) {
	path := filepath.Join(musicDir, devicefs.IndexName)
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if _, derr := os.Stat(musicDir); errors.Is(derr, os.ErrNotExist) {
			return nil, 0, nil // a fresh iPod: nothing on it to keep
		}
		return nil, 0, fmt.Errorf("%w (%s is missing). The iPod is finding its music by reading "+
			"every file; sync it once from your library, then add", ErrAddNoIndex, path)
	case err != nil:
		return nil, 0, fmt.Errorf("%w: %v", ErrAddNoIndex, err)
	}
	old, err := cidx.Decode(b)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %s does not read as an index (%v); sync it once from your library, then add",
			ErrAddNoIndex, path, err)
	}
	replaced := map[uint32]bool{}
	for _, a := range scan.Albums {
		replaced[library.NameHash(a.DeviceFolder)] = true
	}
	seen := map[uint32]bool{}
	for _, r := range old {
		if replaced[r.FolderHash] {
			continue
		}
		if !seen[r.FolderHash] {
			seen[r.FolderHash] = true
			albums++
		}
		recs = append(recs, r)
	}
	return recs, albums, nil
}

// mergeRecords is the index an Add writes: the new albums' records and the
// kept ones, each album's records together and in their own order, albums
// ordered by display name (the firmware sorts its menus itself; this keeps
// the file readable and stable from one add to the next).
func mergeRecords(added, kept []cidx.Record) []cidx.Record {
	type group struct {
		key  string
		recs []cidx.Record
	}
	var groups []*group
	at := map[uint32]*group{}
	for _, list := range [][]cidx.Record{added, kept} {
		for _, r := range list {
			g := at[r.FolderHash]
			if g == nil {
				g = &group{key: strings.ToLower(r.Folder)}
				at[r.FolderHash] = g
				groups = append(groups, g)
			}
			g.recs = append(g.recs, r)
		}
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].key < groups[j].key })
	out := make([]cidx.Record, 0, len(added)+len(kept))
	for _, g := range groups {
		out = append(out, g.recs...)
	}
	return out
}
