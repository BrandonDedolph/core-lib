// SPDX-License-Identifier: Apache-2.0

package flac

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isRG(k string) bool { return strings.HasPrefix(k, "replaygain_") }

func copyTo(t *testing.T, src string) string {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "copy.flac")
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

var rgTags = map[string]string{
	"REPLAYGAIN_TRACK_GAIN": "-6.01 dB", "REPLAYGAIN_TRACK_PEAK": "1.000000",
	"REPLAYGAIN_ALBUM_GAIN": "-5.12 dB", "REPLAYGAIN_ALBUM_PEAK": "1.000000",
}

// The sync writes ReplayGain into the device's copy; --verify must still see
// the copy as the source's file, and must not once anything else differs.
func TestSameExceptReplayGain(t *testing.T) {
	src := taggedFixture(t, 4096)
	dst := copyTo(t, src)
	if err := WriteTags(dst, rgTags, nil, Options{InPlaceOnly: true}); err != nil {
		t.Fatal(err)
	}
	if fileSize(t, src) != fileSize(t, dst) {
		t.Fatal("in-place write changed the size")
	}
	same, err := SameExcept(src, dst, isRG)
	if err != nil || !same {
		t.Fatalf("SameExcept = %v, %v; want true (only ReplayGain differs)", same, err)
	}
	if same, _ := SameExcept(src, dst, func(string) bool { return false }); same {
		t.Error("SameExcept ignoring nothing = true; the ReplayGain tags differ")
	}
	if err := WriteTags(dst, map[string]string{"TITLE": "Something Else"}, nil); err != nil {
		t.Fatal(err)
	}
	if same, _ := SameExcept(src, dst, isRG); same {
		t.Error("a changed TITLE still reads as the same file")
	}
}

func TestSameExceptAudio(t *testing.T) {
	src := taggedFixture(t, 4096)
	dst := copyTo(t, src)
	b, _ := os.ReadFile(dst)
	b[len(b)-1] ^= 0xff
	os.WriteFile(dst, b, 0o644)
	if same, _ := SameExcept(src, dst, isRG); same {
		t.Error("a changed audio byte still reads as the same file")
	}
}

// InPlaceOnly never changes a file's size: with no padding to use it refuses
// and leaves the file exactly as it was.
func TestInPlaceOnlyRefusesARewrite(t *testing.T) {
	path := taggedFixture(t, 0)
	before, _ := os.ReadFile(path)
	err := WriteTags(path, rgTags, nil, Options{InPlaceOnly: true})
	if !errors.Is(err, ErrNoRoom) {
		t.Fatalf("err = %v, want ErrNoRoom", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("the file changed although the write was refused")
	}
}

// A source with no comments gets a comment block in its copy when the sync
// tags it; that alone is not a difference, or every --verify sync would
// send the file again.
func TestSameExceptSourceWithoutComments(t *testing.T) {
	src := writeTemp(t, "bare.flac", BuildFileP(testInfo, nil, nil, 4096))
	dst := copyTo(t, src)
	if err := WriteTags(dst, rgTags, nil, Options{InPlaceOnly: true}); err != nil {
		t.Fatal(err)
	}
	if same, err := SameExcept(src, dst, isRG); err != nil || !same {
		t.Errorf("SameExcept = %v, %v; want true", same, err)
	}
}

// ReadComments reads what ReadTagValues reads, without reading the cover.
func TestReadCommentsSkipsPictures(t *testing.T) {
	path := taggedFixture(t, 4096)
	want, err := ReadTagValues(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadComments(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("ReadComments = %v, want %v", got, want)
	}
	for k, v := range want {
		if strings.Join(got[k], "|") != strings.Join(v, "|") {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if _, err := ReadComments(writeTemp(t, "not.flac", []byte("ID3 not a flac"))); !errors.Is(err, ErrNotFLAC) {
		t.Errorf("non-FLAC: err %v, want ErrNotFLAC", err)
	}
}
