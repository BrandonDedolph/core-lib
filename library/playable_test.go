package library

import "testing"

func TestUnplayable(t *testing.T) {
	for _, c := range []struct {
		rate     uint32
		ch, bits uint8
		want     string
	}{
		{44100, 2, 16, ""}, {48000, 2, 24, ""}, {22050, 1, 16, ""}, {32000, 2, 16, ""}, {0, 0, 0, ""},
		{96000, 2, 24, "96 kHz"}, {88200, 2, 24, "88.2 kHz"}, {192000, 2, 24, "192 kHz"}, {16000, 1, 16, "16 kHz"},
		{44100, 6, 16, "6 channels"}, {44100, 2, 32, "32-bit"},
	} {
		if got := Unplayable(c.rate, c.ch, c.bits); got != c.want {
			t.Errorf("Unplayable(%d, %d, %d) = %q, want %q", c.rate, c.ch, c.bits, got, c.want)
		}
	}
}
