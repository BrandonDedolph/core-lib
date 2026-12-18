// SPDX-License-Identifier: Apache-2.0

// Package loudness measures FLAC files the way ReplayGain 2 does: ITU-R
// BS.1770-4 integrated loudness (K-weighting, 400 ms blocks on a 100 ms hop,
// the -70 LUFS absolute gate and the -10 LU relative gate) and the sample
// peak. It is the measurement libebur128 and ffmpeg's ebur128 filter make; on
// the library it was checked against, ffmpeg and this package agree to the
// hundredth of a dB.
//
// A Measurement keeps the gating blocks as a histogram (0.1 LU bins, each with
// its block count and summed energy), not as a loudness number, so an album's
// loudness is measured over all of its blocks together — the real album
// loudness, not an average of the track numbers — and a cached measurement can
// still take part in an album measured later.
package loudness

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"

	"github.com/mewkiz/flac"
)

// Reference is the loudness the gains bring a track to, in LUFS.
//
// ReplayGain 2's own reference is -18 LUFS. This library uses -14 because the
// FLACs it is fed already carry gains to -14 (the tags streaming-store
// downloads come with: on the library this was written for, every one of 897
// tagged tracks measured exactly 4.00 dB above a -18 measurement). Measuring
// new albums to -18 would make them play 4 dB quieter than everything already
// there. The firmware caps any boost at the tagged peak, so -14 does not clip.
const Reference = -14.0

const (
	absoluteGate = -70.0 // LUFS
	relativeGate = -10.0 // LU below the absolute-gated loudness
	binWidth     = 0.1   // LU per histogram bin
	binLow       = -70.0 // the absolute gate is the histogram's floor
)

// ErrNoAudio is returned for a file too short to hold one 400 ms block.
var ErrNoAudio = errors.New("loudness: shorter than one 400 ms block")

// Bin is one histogram bin: how many gating blocks fell in it and the sum of
// their mean-square energies (channel-weighted, after K-weighting).
type Bin struct {
	I int     `json:"i"` // floor((L - binLow) / binWidth)
	N int     `json:"n"`
	E float64 `json:"e"`
}

// Measurement is one track.
type Measurement struct {
	// Bins hold every block at or above the absolute gate, sorted by I.
	Bins []Bin `json:"bins"`
	// Peak is the largest absolute sample, 1.0 being full scale.
	Peak float64 `json:"peak"`
	// Seconds is the audio's length.
	Seconds float64 `json:"seconds"`
}

// Integrated is the gated loudness, in LUFS, of the measurements taken
// together: one measurement is a track, several are an album. It is -inf
// when no block clears the absolute gate (silence).
func Integrated(ms ...Measurement) float64 {
	merged := map[int]Bin{}
	for _, m := range ms {
		for _, b := range m.Bins {
			x := merged[b.I]
			x.I, x.N, x.E = b.I, x.N+b.N, x.E+b.E
			merged[b.I] = x
		}
	}
	var n int
	var e float64
	for _, b := range merged {
		n += b.N
		e += b.E
	}
	if n == 0 {
		return math.Inf(-1)
	}
	gate := energyToLUFS(e/float64(n)) + relativeGate
	n, e = 0, 0
	for _, b := range merged {
		// A bin is in when its centre clears the gate. Only the one bin the
		// gate falls inside is decided approximately, and its blocks sit
		// within 0.05 LU of the gate, ten below the loudness being measured.
		if binLow+(float64(b.I)+0.5)*binWidth >= gate {
			n += b.N
			e += b.E
		}
	}
	if n == 0 {
		return math.Inf(-1)
	}
	return energyToLUFS(e / float64(n))
}

// Gain is the ReplayGain for a loudness: the dB that brings it to Reference.
// Silence gets 0.
func Gain(lufs float64) float64 {
	if math.IsInf(lufs, 0) || math.IsNaN(lufs) {
		return 0
	}
	return Reference - lufs
}

// Peak is the largest peak of the measurements.
func Peak(ms ...Measurement) float64 {
	p := 0.0
	for _, m := range ms {
		p = math.Max(p, m.Peak)
	}
	return p
}

func energyToLUFS(e float64) float64 { return -0.691 + 10*math.Log10(e) }

// File measures the FLAC at path.
func File(path string) (Measurement, error) {
	f, err := os.Open(path)
	if err != nil {
		return Measurement{}, err
	}
	defer f.Close()
	return Reader(f)
}

// Reader measures a FLAC stream.
func Reader(r io.Reader) (Measurement, error) {
	s, err := flac.New(r)
	if err != nil {
		return Measurement{}, fmt.Errorf("loudness: %w", err)
	}
	defer s.Close()
	info := s.Info
	if info.SampleRate == 0 || info.NChannels == 0 || info.BitsPerSample == 0 {
		return Measurement{}, fmt.Errorf("loudness: stream info says %d Hz, %d channels, %d bits", info.SampleRate, info.NChannels, info.BitsPerSample)
	}
	m := newMeter(int(info.SampleRate), int(info.NChannels), int(info.BitsPerSample))
	for {
		fr, err := s.ParseNext()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Measurement{}, fmt.Errorf("loudness: %w", err)
		}
		m.frame(fr.Subframes[0].NSamples, func(ch, i int) int32 { return fr.Subframes[ch].Samples[i] })
	}
	return m.result()
}

// meter is the BS.1770 measurement as it streams.
type meter struct {
	rate, channels int
	scale          float64 // 1 / full scale
	f              []kfilter
	sub            int       // samples per 100 ms sub-block
	inSub          int       // samples so far in the current sub-block
	acc            float64   // weighted sum of squares in the current sub-block
	subs           []float64 // the last four sub-blocks' mean squares
	bins           map[int]*Bin
	peak           float64
	samples        int64
}

func newMeter(rate, channels, bits int) *meter {
	m := &meter{
		rate:     rate,
		channels: channels,
		scale:    1 / float64(int64(1)<<(bits-1)),
		sub:      rate / 10,
		bins:     map[int]*Bin{},
	}
	for c := 0; c < channels; c++ {
		m.f = append(m.f, newKFilter(float64(rate)))
	}
	return m
}

// frame takes n samples per channel.
func (m *meter) frame(n int, sample func(ch, i int) int32) {
	for i := 0; i < n; i++ {
		var sq float64
		for c := 0; c < m.channels; c++ {
			x := float64(sample(c, i)) * m.scale
			if a := math.Abs(x); a > m.peak {
				m.peak = a
			}
			y := m.f[c].step(x)
			// Channel weight: 1.0 for left, right and centre, 1.41 for the
			// surrounds. The iPod plays mono and stereo only, and the
			// firmware refuses anything wider, so every channel here is 1.0.
			sq += y * y
		}
		m.acc += sq
		m.inSub++
		m.samples++
		if m.inSub == m.sub {
			m.endSub()
		}
	}
}

func (m *meter) endSub() {
	m.subs = append(m.subs, m.acc/float64(m.sub))
	m.acc, m.inSub = 0, 0
	if len(m.subs) < 4 {
		return
	}
	if len(m.subs) > 4 {
		m.subs = m.subs[1:]
	}
	e := (m.subs[0] + m.subs[1] + m.subs[2] + m.subs[3]) / 4
	if e <= 0 {
		return
	}
	l := energyToLUFS(e)
	if l < absoluteGate {
		return
	}
	i := int(math.Floor((l - binLow) / binWidth))
	b := m.bins[i]
	if b == nil {
		b = &Bin{I: i}
		m.bins[i] = b
	}
	b.N++
	b.E += e
}

func (m *meter) result() (Measurement, error) {
	if m.samples < int64(m.sub)*4 {
		return Measurement{}, ErrNoAudio
	}
	out := Measurement{Peak: m.peak, Seconds: float64(m.samples) / float64(m.rate)}
	for _, b := range m.bins {
		out.Bins = append(out.Bins, *b)
	}
	sort.Slice(out.Bins, func(a, b int) bool { return out.Bins[a].I < out.Bins[b].I })
	return out, nil
}

// kfilter is BS.1770's K-weighting: a high-shelf (the head) then a high-pass
// (RLB), as two biquads. The coefficients are derived for the stream's rate
// from the analogue prototype, the way libebur128 does, rather than taken
// from the standard's 48 kHz table, so 44.1 kHz is measured exactly too.
type kfilter struct {
	b0, b1, b2, a1, a2 float64 // shelf
	c0, c1, c2, d1, d2 float64 // high-pass
	x1, x2, y1, y2     float64
	u1, u2, z1, z2     float64
}

func newKFilter(fs float64) kfilter {
	var k kfilter
	{
		f0, g, q := 1681.974450955533, 3.999843853973347, 0.7071752369554196
		K := math.Tan(math.Pi * f0 / fs)
		vh := math.Pow(10, g/20)
		vb := math.Pow(vh, 0.4996667741545416)
		a0 := 1 + K/q + K*K
		k.b0 = (vh + vb*K/q + K*K) / a0
		k.b1 = 2 * (K*K - vh) / a0
		k.b2 = (vh - vb*K/q + K*K) / a0
		k.a1 = 2 * (K*K - 1) / a0
		k.a2 = (1 - K/q + K*K) / a0
	}
	{
		f0, q := 38.13547087602444, 0.5003270373238773
		K := math.Tan(math.Pi * f0 / fs)
		a0 := 1 + K/q + K*K
		k.c0, k.c1, k.c2 = 1, -2, 1
		k.d1 = 2 * (K*K - 1) / a0
		k.d2 = (1 - K/q + K*K) / a0
	}
	return k
}

func (k *kfilter) step(x float64) float64 {
	y := k.b0*x + k.b1*k.x1 + k.b2*k.x2 - k.a1*k.y1 - k.a2*k.y2
	k.x2, k.x1 = k.x1, x
	k.y2, k.y1 = k.y1, y
	z := k.c0*y + k.c1*k.u1 + k.c2*k.u2 - k.d1*k.z1 - k.d2*k.z2
	k.u2, k.u1 = k.u1, y
	k.z2, k.z1 = k.z1, z
	return z
}
