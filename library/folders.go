package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ScanFolders is ScanTree for a hand-picked set of folders, as "add these
// to the iPod" gets them: each path is either an album (it has audio files,
// or "Disc N" folders of them) or a folder of albums, one level down.
//
// An album's name comes from its first track's TAGS: the album artist (or
// artist) and the album. Never from the folder name: a folder from outside
// the library may say "Artist - Album" or "Album - Artist" (this library's
// own order), and reading one as the other put albums on the iPod under
// their album title as the artist. An album without those tags is left
// out, and Skipped says why; so is one with songs the iPod cannot play
// (Album.UnplayableText). The same album picked twice is scanned once.
func ScanFolders(paths []string, o Options) (*Scan, error) {
	o = o.withDefaults()
	scan := &Scan{}
	seen := map[string]string{} // FAT-folded DeviceFolder -> the dir that claimed it
	add := func(dir string) error {
		files, warns, err := discTracks(dir)
		if err != nil {
			return err
		}
		scan.Warnings = append(scan.Warnings, warns...)
		if len(files) == 0 {
			return nil
		}
		artist, album := albumFromTags(files[0].path, o)
		if artist == "" || album == "" {
			scan.Skipped = append(scan.Skipped, dir+" (no album and artist tags: tag the songs, then add it)")
			return nil
		}
		a, err := scanAlbum(dir, artist, FatSafe(album), files, o, scan)
		if err != nil {
			return err
		}
		if why := a.UnplayableText(); why != "" {
			scan.Skipped = append(scan.Skipped, dir+" ("+why+")")
			return nil
		}
		key := strings.ToLower(a.DeviceFolder)
		if prev, dup := seen[key]; dup {
			scan.Skipped = append(scan.Skipped, fmt.Sprintf("%s (the same album as %s)", dir, prev))
			return nil
		}
		seen[key] = dir
		scan.Albums = append(scan.Albums, a)
		return nil
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || !st.IsDir() {
			return nil, fmt.Errorf("not a folder: %s", p)
		}
		before := len(scan.Albums) + len(scan.Skipped)
		if files, _, err := discTracks(p); err == nil && len(files) > 0 {
			if err := add(p); err != nil {
				return nil, err
			}
			continue
		}
		names, err := readDirNames(p)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			sub := filepath.Join(p, n)
			if fi, err := os.Stat(sub); err == nil && fi.IsDir() {
				if err := add(sub); err != nil {
					return nil, err
				}
			}
		}
		if len(scan.Albums)+len(scan.Skipped) == before {
			scan.Skipped = append(scan.Skipped, p+" (no .flac or .mp3 files in it or in the folders inside it)")
		}
	}
	return scan, nil
}

// albumFromTags names an album from one of its tracks: album artist first
// (a compilation's tracks each carry their own artist), then artist.
func albumFromTags(path string, o Options) (artist, album string) {
	var tags map[string]string
	if strings.EqualFold(filepath.Ext(path), ".mp3") {
		if m, err := o.MP3Meta(path); err == nil {
			tags = m.Tags
		}
	} else if m, err := o.Meta(path); err == nil {
		tags = m.Tags
	}
	for _, k := range []string{"albumartist", "album_artist", "album artist", "artist"} {
		if v := strings.TrimSpace(tags[k]); v != "" {
			artist = v
			break
		}
	}
	return artist, strings.TrimSpace(tags["album"])
}
