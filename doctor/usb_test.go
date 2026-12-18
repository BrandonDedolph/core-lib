// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"strings"
	"testing"
)

// The log of 2026-12-17, trimmed: an earlier session, then the current one,
// mounted dirty, with two transfers cut short.
const kernelLogFixture = `usb 3-3: Product: iPod
sd 3:0:0:0: [sdb] Attached SCSI removable disk
FAT-fs (sdb2): Volume was not properly unmounted. Some data may be corrupt. Please run fsck.
sd 3:0:0:0: [sdb] Unaligned partial completion (resid=65441, sector_sz=2048)
I/O error, dev sdb, sector 6973768 op 0x0:(READ) flags 0x80700 phys_seg 30 prio class 2
apple-mfi-fastcharge 3-3: USB disconnect, device number 4
sd 3:0:0:0: [sdb] Attached SCSI removable disk
FAT-fs (sdb2): Volume was not properly unmounted. Some data may be corrupt. Please run fsck.
sd 3:0:0:0: [sdb] Unaligned partial completion (resid=110497, sector_sz=2048)
I/O error, dev sdb, sector 18398920 op 0x0:(READ) flags 0x80700 phys_seg 29 prio class 2
sd 3:0:0:0: [sdb] Unaligned partial completion (resid=101281, sector_sz=2048)
I/O error, dev sdb, sector 57582008 op 0x0:(READ) flags 0x84700 phys_seg 30 prio class 2
`

func checkNamed(checks []Check, name string) *Check {
	for i := range checks {
		if checks[i].Name == name {
			return &checks[i]
		}
	}
	return nil
}

func TestUSBChecksReadTheCurrentSession(t *testing.T) {
	got := usbChecks(usbFacts{Partition: "sdb2", Disk: "sdb", Log: kernelLogFixture, MaxSectors: 240})
	e := checkNamed(got, "eject")
	if e == nil || e.State != Warn || !strings.Contains(e.Text, "fsck.vfat -n /dev/sdb2") {
		t.Errorf("eject check = %+v, want a WARN naming fsck.vfat -n /dev/sdb2", e)
	}
	u := checkNamed(got, "usb")
	if u == nil || u.State != Warn {
		t.Fatalf("usb check = %+v, want WARN", u)
	}
	// Only the current session counts: two cuts, not three.
	if !strings.Contains(u.Text, "2 transfer(s) cut short and 2 read error(s)") || !strings.Contains(u.Text, IPodMaxSectorsRule) {
		t.Errorf("usb text = %q, want this session's counts and the udev rule", u.Text)
	}
}

func TestUSBChecksWithTheCap(t *testing.T) {
	got := usbChecks(usbFacts{Partition: "sdb2", Disk: "sdb", Log: kernelLogFixture, MaxSectors: 64})
	if u := checkNamed(got, "usb"); u == nil || u.State != Warn || !strings.Contains(u.Text, "another cable") {
		t.Errorf("capped, still failing: %+v, want the cable advice", u)
	}
	clean := "sd 3:0:0:0: [sdb] Attached SCSI removable disk\n"
	got = usbChecks(usbFacts{Partition: "sdb2", Disk: "sdb", Log: clean, MaxSectors: 64})
	if len(got) != 1 || got[0].State != OK {
		t.Errorf("capped, clean: %+v, want one OK", got)
	}
	if got := usbChecks(usbFacts{Partition: "sdb2", Disk: "sdb", Log: clean, MaxSectors: 240}); len(got) != 0 {
		t.Errorf("uncapped, clean: %+v, want nothing said", got)
	}
}

func TestUSBChecksOtherDisksAndNoLog(t *testing.T) {
	if got := usbChecks(usbFacts{Partition: "sdc1", Disk: "sdc", Log: kernelLogFixture, MaxSectors: 240}); len(got) != 0 {
		t.Errorf("another disk's log lines were counted: %+v", got)
	}
	if got := usbChecks(usbFacts{Partition: "sdb2", Disk: "sdb", MaxSectors: 240}); len(got) != 0 {
		t.Errorf("no log: %+v", got)
	}
}
