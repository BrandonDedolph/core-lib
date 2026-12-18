// SPDX-License-Identifier: Apache-2.0

//go:build linux

package doctor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps every test off this machine's kernel log and sysfs.
func TestMain(m *testing.M) {
	kernelLog = func() (string, error) { return "", errors.New("no kernel log in tests") }
	sysRoot = filepath.Join(os.TempDir(), "core-doctor-no-sysroot")
	os.Exit(m.Run())
}

// A fake /proc and /sys: the iPod volume at "/run/media/me/MY IPOD",
// mounted from sdb2 on sdb, max_sectors 240.
func fakeSys(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("proc/self/mountinfo",
		"22 1 0:21 / /proc rw - proc proc rw\n"+
			"120 30 8:18 / /run/media/me/MY\\040IPOD rw,nosuid - vfat /dev/sdb2 rw,flush\n")
	write("sys/devices/usb/sdb/sdb2/partition", "2\n")
	write("sys/devices/usb/sdb/device/max_sectors", "240\n")
	write("sys/block/sdb/device/max_sectors", "240\n")
	if err := os.MkdirAll(filepath.Join(root, "sys/class/block"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "sys/devices/usb/sdb/sdb2"), filepath.Join(root, "sys/class/block/sdb2")); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestConnectionChecksFindTheDisk(t *testing.T) {
	old, oldLog := sysRoot, kernelLog
	t.Cleanup(func() { sysRoot, kernelLog = old, oldLog })
	sysRoot = fakeSys(t)
	kernelLog = func() (string, error) { return kernelLogFixture, nil }

	if p := mountSource("/run/media/me/MY IPOD/"); p != "sdb2" {
		t.Fatalf("mountSource = %q, want sdb2 (the \\040 in mountinfo is a space)", p)
	}
	if d := parentDisk("sdb2"); d != "sdb" {
		t.Fatalf("parentDisk = %q, want sdb", d)
	}
	got := connectionChecks("/run/media/me/MY IPOD")
	if checkNamed(got, "eject") == nil || checkNamed(got, "usb") == nil {
		t.Errorf("checks = %+v, want eject and usb", got)
	}
	if got := connectionChecks("/home/me/Music"); got != nil {
		t.Errorf("a folder that is not a mount: %+v", got)
	}
}
