package library

import (
	"fmt"
	"sort"
	"strings"
)

// The firmware's limits on what it can play, from core-firmware:
//
//   - sample rate: the WM8758 codec is clocked for 22.05, 24, 32, 44.1 and
//     48 kHz only (core/hal/hw/wm8758.c). A track at any other rate opens,
//     the DAC refuses the rate, and the player skips it without a word
//     (core/player/player.c). Hi-res FLAC at 88.2 or 96 kHz is the common
//     case.
//   - channels: mono and stereo; more is refused at open (codecs/dr_flac/flac.c).
//   - FLAC bit depth: 8 to 24 bits decode (to 16-bit, dithered); 32-bit
//     frames are rejected by the decoder.
//
// MP3 is MPEG-1/2 Layer III; its rates come out of the same set above
// (MPEG-2 16 kHz and MPEG-2.5 are refused at open).
var playableRates = map[uint32]bool{22050: true, 24000: true, 32000: true, 44100: true, 48000: true}

// Unplayable is why the iPod cannot play a track with this stream, or ""
// when it can. Zero values mean "not known" and pass.
func Unplayable(rate uint32, channels, bits uint8) string {
	switch {
	case rate != 0 && !playableRates[rate]:
		return khz(rate)
	case channels > 2:
		return fmt.Sprintf("%d channels", channels)
	case bits > 24:
		return fmt.Sprintf("%d-bit", bits)
	}
	return ""
}

// khz is "96 kHz", "88.2 kHz".
func khz(rate uint32) string {
	if rate%1000 == 0 {
		return fmt.Sprintf("%d kHz", rate/1000)
	}
	return fmt.Sprintf("%.1f kHz", float64(rate)/1000)
}

// UnplayableText is an album's problem in one line: "12 of 12 songs are
// 96 kHz, which the iPod skips (it plays 22.05–48 kHz, stereo, up to
// 24-bit)". "" when every song plays.
func (a Album) UnplayableText() string {
	why := map[string]int{}
	n := 0
	for _, t := range a.Tracks {
		if t.Unplayable != "" {
			why[t.Unplayable]++
			n++
		}
	}
	if n == 0 {
		return ""
	}
	var parts []string
	for w := range why {
		parts = append(parts, w)
	}
	sort.Strings(parts)
	verb := "songs are"
	if n == 1 {
		verb = "song is"
	}
	return fmt.Sprintf("%d of %d %s %s, which the iPod skips (it plays 22.05–48 kHz, stereo, up to 24-bit)",
		n, len(a.Tracks), verb, strings.Join(parts, " / "))
}
