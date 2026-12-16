package session

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/BrandonDedolph/core-lib/coreart"
)

// Album pictures: the cover a front end draws for an album folder, read
// from the music itself and never from the iPod's 120 px sidecar.

// ErrNoThumb reports that an album folder has no picture anywhere: no
// embedded cover and no cover file. It is an ordinary outcome — the tile
// falls back to the coloured plate with the album's initial — so it is a
// sentinel rather than a message.
var ErrNoThumb = errors.New("app: this album has no cover picture")

// coverFiles are the picture files a folder may carry beside its tracks,
// tried in this order (any case, .jpg, .jpeg or .png) when no track has an
// embedded cover.
var coverFiles = []string{"cover", "folder", "front"}

// AlbumPicture decodes one album folder's own cover — the first track's
// embedded front cover, else cover.jpg / folder.jpg / front.jpg in the
// folder (or the album folder above a Disc N one) — scaled down to fit px
// device pixels, the size it is about to be drawn at. Never the device's
// folder.art sidecar: that is a 120 px RGB565 thumbnail made for the iPod's
// screen, and scaled up into a tile it is the blurry cover the app used to
// show. Called off the UI goroutine by the cover cache.
func AlbumPicture(dir string, px int) (image.Image, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, ErrNoThumb
	}
	if first, err := coreart.FirstAudio(dir); err == nil && first != "" {
		if Pic, err := coreart.ReadCover(first); err == nil && Pic != nil {
			if img, err := coreart.FromPicture(Pic); err == nil {
				return Downscale(img, px), nil
			}
		}
	}
	for _, d := range []string{dir, AlbumRoot(dir)} {
		if img := coverFile(d); img != nil {
			return Downscale(img, px), nil
		}
		if d == AlbumRoot(dir) {
			break
		}
	}
	return nil, ErrNoThumb
}

// coverFile is the first of coverFiles in dir that decodes, or nil.
func coverFile(dir string) image.Image {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, want := range coverFiles {
		for _, e := range ents {
			name := strings.ToLower(e.Name())
			ext := filepath.Ext(name)
			if e.IsDir() || strings.TrimSuffix(name, ext) != want ||
				(ext != ".jpg" && ext != ".jpeg" && ext != ".png") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			if img, _, err := image.Decode(bytes.NewReader(b)); err == nil {
				return img
			}
		}
	}
	return nil
}

// Downscale fits img inside a size x size box, keeping its aspect ratio. A
// cover is square in practice; the ratio is kept anyway, because a 4:3 scan of
// a gatefold squashed into a square is the kind of thing that looks like a
// rendering bug.
func Downscale(img image.Image, size int) image.Image {
	if img == nil || size <= 0 {
		return img
	}
	b := img.Bounds()
	if b.Dx() <= size && b.Dy() <= size {
		return img
	}
	w, h := b.Dx(), b.Dy()
	if w >= h {
		h = h * size / w
		w = size
	} else {
		w = w * size / h
		h = size
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	return dst
}

// tileTitle is what goes under the picture: the album half of
// "Artist - Album" when there is one, because every tile in a row carrying
// the same artist's name truncated at the same point is a column of identical
// strings.
func TileTitle(a Album) string {
	t := a.Title
	if t == "" {
		t = filepath.Base(a.Dir)
	}
	if i := strings.Index(t, " - "); i > 0 && i+3 < len(t) {
		return t[i+3:]
	}
	return t
}

// artistPicKey is the part of an artist's cache key that does not change
// with the size: the name and the album folders, in mosaic order.
func ArtistPicKey(ar Artist, albums []Album) string {
	var b strings.Builder
	b.WriteString(ar.Name)
	for _, i := range ar.Albums {
		b.WriteByte('\x00')
		b.WriteString(albums[i].Dir)
	}
	return b.String()
}
