// SPDX-License-Identifier: Apache-2.0

package loudness

import (
	"math"
	"testing"
)

// sine feeds seconds of a stereo 1 kHz sine at dBFS (peak) into m.
func sine(m *meter, dbfs, seconds float64) {
	amp := math.Pow(10, dbfs/20) * float64(int64(1)<<(m.bitsForTest()-1)-1)
	n := int(seconds * float64(m.rate))
	start := m.samples
	m.frame(n, func(ch, i int) int32 {
		t := float64(start+int64(i)) / float64(m.rate)
		return int32(math.Round(amp * math.Sin(2*math.Pi*1000*t)))
	})
}

func (m *meter) bitsForTest() int { return int(math.Round(-math.Log2(m.scale))) + 1 }

func measure(t *testing.T, m *meter) Measurement {
	t.Helper()
	r, err := m.result()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// EBU Tech 3341 test cases 1 and 2: a stereo 1 kHz sine reads its own level.
func TestSineReadsItsLevel(t *testing.T) {
	for _, rate := range []int{44100, 48000, 22050, 32000} {
		for _, db := range []float64{-23, -33} {
			m := newMeter(rate, 2, 16)
			sine(m, db, 20)
			got := Integrated(measure(t, m))
			if math.Abs(got-db) > 0.1 {
				t.Errorf("%d Hz, %v dBFS sine: %.2f LUFS, want %v ±0.1", rate, db, got, db)
			}
		}
	}
}

// EBU Tech 3341 test case 3: -36, -23, -36 dBFS (10 s, 60 s, 10 s). The
// relative gate drops the quiet parts, so it reads -23.
func TestRelativeGate(t *testing.T) {
	m := newMeter(48000, 2, 24)
	sine(m, -36, 10)
	sine(m, -23, 60)
	sine(m, -36, 10)
	if got := Integrated(measure(t, m)); math.Abs(got+23) > 0.1 {
		t.Errorf("got %.2f LUFS, want -23 ±0.1", got)
	}
}

// EBU Tech 3341 test case 5: -26, -20, -26 dBFS (20 s, 20.1 s, 20 s) reads
// -23: neither part is gated out.
func TestRelativeGateKeepsNearParts(t *testing.T) {
	m := newMeter(48000, 2, 16)
	sine(m, -26, 20)
	sine(m, -20, 20.1)
	sine(m, -26, 20)
	if got := Integrated(measure(t, m)); math.Abs(got+23) > 0.1 {
		t.Errorf("got %.2f LUFS, want -23 ±0.1", got)
	}
}

// An album is measured over its blocks, not as the average of its tracks: a
// quiet track that is mostly gated out against the album's loud one counts
// for little.
func TestAlbumIsMeasuredTogether(t *testing.T) {
	loud := newMeter(48000, 2, 16)
	sine(loud, -10, 60)
	quiet := newMeter(48000, 2, 16)
	sine(quiet, -30, 60)
	a, b := measure(t, loud), measure(t, quiet)
	if got := Integrated(a, b); math.Abs(got+10) > 0.1 {
		t.Errorf("album %.2f LUFS, want -10 (the quiet track is 20 LU down and gated)", got)
	}
	if got := Integrated(b); math.Abs(got+30) > 0.1 {
		t.Errorf("quiet track alone %.2f LUFS, want -30", got)
	}
}

func TestPeakAndGain(t *testing.T) {
	m := newMeter(44100, 2, 16)
	sine(m, -6, 5)
	r := measure(t, m)
	if want := math.Pow(10, -6.0/20); math.Abs(r.Peak-want) > 0.001 {
		t.Errorf("peak %.4f, want %.4f", r.Peak, want)
	}
	if g := Gain(Integrated(r)); math.Abs(g-(Reference+6)) > 0.1 {
		t.Errorf("gain %+.2f, want %+.2f", g, Reference+6)
	}
	if g := Gain(math.Inf(-1)); g != 0 {
		t.Errorf("silence gain %v, want 0", g)
	}
}

func TestSilenceAndShort(t *testing.T) {
	m := newMeter(48000, 2, 16)
	m.frame(48000*2, func(int, int) int32 { return 0 })
	r := measure(t, m)
	if l := Integrated(r); !math.IsInf(l, -1) {
		t.Errorf("silence: %v LUFS, want -inf", l)
	}
	short := newMeter(48000, 2, 16)
	sine(short, -20, 0.3)
	if _, err := short.result(); err != ErrNoAudio {
		t.Errorf("0.3 s: err %v, want ErrNoAudio", err)
	}
}
