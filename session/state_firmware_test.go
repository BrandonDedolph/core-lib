package session

import "testing"

func TestCompareFirmware(t *testing.T) {
	for _, c := range []struct {
		fw, tag string
		want    int
	}{
		{"v0.4.0 (build v0.4.0)", "v0.4.1", -1},
		{"v0.4.1 (build v0.4.1)", "v0.4.1", 0},
		{"v0.5.0 (build v0.5.0)", "v0.4.1", 1},
		// The case that matters: a development build past the release.
		{"v0.4.1-chglog (build v0.4.1-9-gb2dac80-chglog)", "v0.4.1", 1},
		{"v0.4.1 (build v0.4.1-1-gabc1234)", "v0.4.1", 1},
		{"v0.4.1 (build v0.4.1-0-gabc1234)", "v0.4.1", 0},
		{"v0.4.1-rc1 (build v0.4.1-rc1)", "v0.4.1", -1},
		{"v0.4.1-chglog (build v0.4.1-9-gb2dac80-chglog)", "v0.4.2", -1},
		{"unknown (no version marker; images before v0.1.3 carry none)", "v0.4.1", -1},
		{"", "v0.4.1", -1},
		{"v0.4.1 (build v0.4.1-9-gb2dac80; WARNING: 2 version markers in this image, reporting the first)", "v0.4.1", 1},
	} {
		if got := CompareFirmware(c.fw, c.tag); got != c.want {
			t.Errorf("CompareFirmware(%q, %q) = %d, want %d", c.fw, c.tag, got, c.want)
		}
	}
}

func TestNoUpdateBackwards(t *testing.T) {
	s := &State{Release: Release{Checked: true, Tag: "v0.4.1"}}
	s.Device.Firmware = "v0.4.1-chglog (build v0.4.1-9-gb2dac80-chglog)"
	if s.UpdateAvailable() || !s.FirmwareAhead() {
		t.Errorf("a build 9 commits past v0.4.1: UpdateAvailable %v, FirmwareAhead %v", s.UpdateAvailable(), s.FirmwareAhead())
	}
	s.Device.Firmware = "v0.4.0 (build v0.4.0)"
	if !s.UpdateAvailable() || s.FirmwareAhead() {
		t.Error("v0.4.0 under a v0.4.1 release is an update")
	}
}
