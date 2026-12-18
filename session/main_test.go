// SPDX-License-Identifier: Apache-2.0

package session

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps the ReplayGain measurement cache a sync writes out of the
// user's cache directory.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "core-session-")
	if err != nil {
		panic(err)
	}
	loudnessCachePath = func() (string, error) { return filepath.Join(dir, "loudness.json"), nil }
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
