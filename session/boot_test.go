package session

import (
	"testing"
	"time"

	"github.com/BrandonDedolph/core-lib/doctor"
)

func TestBootWords(t *testing.T) {
	at := time.Date(2026, 11, 1, 14, 3, 0, 0, time.UTC)
	cases := []struct {
		rep   doctor.BootReport
		line  string
		stale bool
	}{
		{doctor.BootReport{State: doctor.BootCurrent, Version: "v0.2.2", Boot: doctor.BootFacts{At: at}},
			"Core v0.2.2, started Nov 1 at 14:03", false},
		{doctor.BootReport{State: doctor.BootCurrent, Version: "v0.2.2"}, "Core v0.2.2", false},
		{doctor.BootReport{State: doctor.BootNotYet, Version: "v0.2.1", Boot: doctor.BootFacts{At: at}},
			"Has not started the new firmware yet", true},
		{doctor.BootReport{State: doctor.BootUnknownBuild, Boot: doctor.BootFacts{At: at}},
			"Started Nov 1 at 14:03 — which build is not recorded", false},
		{doctor.BootReport{State: doctor.BootUnknownBuild}, "Started, but which build is not recorded", false},
		{doctor.BootReport{State: doctor.BootNone}, "No start recorded in the iPod's log yet", false},
		{doctor.BootReport{State: doctor.BootNoLog}, "", false},
	}
	for _, tc := range cases {
		line, stale := bootWords(tc.rep, time.UTC)
		if line != tc.line || stale != tc.stale {
			t.Errorf("state %d: got %q %v, want %q %v", tc.rep.State, line, stale, tc.line, tc.stale)
		}
	}
}
