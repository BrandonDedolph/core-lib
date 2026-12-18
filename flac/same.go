// SPDX-License-Identifier: Apache-2.0

package flac

import (
	"bytes"
	"fmt"
	"io"
	"os"
)

// SameExcept reports whether the FLAC files a and b are the same file apart
// from the Vorbis comments ignore names (it is given the key, lower-cased)
// and their PADDING: the same audio frames byte for byte, the same metadata
// blocks in the same order, and the same comments in the same order once the
// ignored ones are taken out.
//
// It is how a sync with --verify sees that the device's copy is still the
// source's file after the sync itself wrote ReplayGain tags into the copy:
// those tags are the only difference, and the padding they used up is the
// only other one.
func SameExcept(a, b string, ignore func(key string) bool) (bool, error) {
	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()
	ca, err := readChain(fa)
	if err != nil {
		return false, fmt.Errorf("%s: %w", a, err)
	}
	cb, err := readChain(fb)
	if err != nil {
		return false, fmt.Errorf("%s: %w", b, err)
	}
	ka, err := comparable(ca.blocks, ignore)
	if err != nil {
		return false, fmt.Errorf("%s: %w", a, err)
	}
	kb, err := comparable(cb.blocks, ignore)
	if err != nil {
		return false, fmt.Errorf("%s: %w", b, err)
	}
	if !bytes.Equal(ka, kb) {
		return false, nil
	}
	sa, err := fa.Stat()
	if err != nil {
		return false, err
	}
	sb, err := fb.Stat()
	if err != nil {
		return false, err
	}
	if sa.Size()-ca.audioOff != sb.Size()-cb.audioOff {
		return false, nil
	}
	ra := io.NewSectionReader(fa, ca.audioOff, sa.Size()-ca.audioOff)
	rb := io.NewSectionReader(fb, cb.audioOff, sb.Size()-cb.audioOff)
	bufA, bufB := make([]byte, 256<<10), make([]byte, 256<<10)
	for {
		na, ea := io.ReadFull(ra, bufA)
		nb, eb := io.ReadFull(rb, bufB)
		if na != nb || !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false, nil
		}
		if ea == io.EOF || ea == io.ErrUnexpectedEOF {
			return eb == io.EOF || eb == io.ErrUnexpectedEOF, nil
		}
		if ea != nil {
			return false, ea
		}
		if eb != nil {
			return false, eb
		}
	}
}

// comparable lays the metadata out for comparison: every block but PADDING,
// and the comment block with the ignored comments taken out.
func comparable(blocks []metaBlock, ignore func(string) bool) ([]byte, error) {
	var out []byte
	for _, b := range blocks {
		if b.typ == blockPadding {
			continue
		}
		body := b.body
		if b.typ == blockVorbisComment {
			vc, err := splitComments(b.body)
			if err != nil {
				return nil, err
			}
			var kept []byte
			n := 0
			for _, raw := range vc.comments {
				if k, _, ok := commentKV(raw); ok && ignore(k) {
					continue
				}
				kept = appendU32LE(kept, uint32(len(raw)))
				kept = append(kept, raw...)
				n++
			}
			if n == 0 {
				// Nothing but ignored comments: the same as no comment
				// block at all. A source with none gets one (vendor
				// "core") when the sync tags its copy, and that must not
				// read as a difference.
				continue
			}
			body = append(append([]byte(nil), vc.vendor...), kept...)
		}
		out = append(out, b.typ)
		out = appendU32LE(out, uint32(len(body)))
		out = append(out, body...)
	}
	return out, nil
}
