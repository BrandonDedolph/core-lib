// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"fmt"
	"strings"
)

// The connection, as the host's kernel saw it.
//
// Two things happen to an iPod on the cable that nothing on the volume
// records, and both cost music:
//
//   - It was unplugged, or left disk mode, without being ejected. Writes the
//     host still had queued never reached the disk; on 2026-12-17 that left
//     five songs whose file-allocation chains were never written. Linux says
//     so when it next mounts the volume ("Volume was not properly
//     unmounted").
//   - Apple's disk mode on the 5G/5.5G (05ac:1209) cuts a large read short
//     after a long run of them, the host resets the device, and eventually it
//     stops answering USB altogether. Capping each transfer at 32 KiB stopped
//     it on the same iPod; the cap is a udev rule.
//
// These checks read the kernel log and sysfs, so they are Linux only; on
// other systems there is nothing to read and no line is printed.

// IPodMaxSectorsRule is the udev rule that caps the transfers, for a front
// end to show or install as /etc/udev/rules.d/73-ipod-max-sectors.rules.
const IPodMaxSectorsRule = `ACTION=="add|change", SUBSYSTEM=="block", ENV{DEVTYPE}=="disk", ENV{ID_VENDOR_ID}=="05ac", ENV{ID_MODEL_ID}=="1209", ATTR{device/max_sectors}="64"`

// cappedSectors is the cap, in 512-byte sectors (32 KiB).
const cappedSectors = 64

// usbFacts is what the platform half gathered.
type usbFacts struct {
	Partition string // "sdb2"
	Disk      string // "sdb"
	Log       string // the kernel log since boot, one message per line
	// MaxSectors is /sys/block/<disk>/device/max_sectors; 0 when unknown.
	MaxSectors int
}

// usbChecks reads the kernel log for the volume's disk, from the last time it
// was attached.
func usbChecks(f usbFacts) []Check {
	if f.Disk == "" || f.Log == "" {
		return nil
	}
	lines := strings.Split(f.Log, "\n")
	attached := -1
	for i, l := range lines {
		if strings.Contains(l, "["+f.Disk+"] Attached SCSI") {
			attached = i
		}
	}
	if attached < 0 {
		return nil // attached before the log starts: nothing to say about it
	}
	var dirty bool
	var cut, ioErrs int
	for _, l := range lines[attached+1:] {
		switch {
		case f.Partition != "" && strings.Contains(l, "FAT-fs ("+f.Partition+"): Volume was not properly unmounted"):
			dirty = true
		case strings.Contains(l, "["+f.Disk+"] Unaligned partial completion"):
			cut++
		case strings.Contains(l, "I/O error, dev "+f.Disk+","):
			ioErrs++
		}
	}

	r := &report{}
	if dirty {
		r.line(Warn, "eject", "the iPod was last unplugged without being ejected, so writes may not "+
			"have reached it; eject before unplugging (e in core-tui, `core eject`), and if songs are "+
			"missing or will not play, check the disk with `sudo fsck.vfat -n /dev/%s` while it is unmounted",
			f.Partition)
	}
	if cut > 0 || ioErrs > 0 {
		what := fmt.Sprintf("%d transfer(s) cut short and %d read error(s) on the cable since it was plugged in", cut, ioErrs)
		if f.MaxSectors > cappedSectors {
			r.line(Warn, "usb", "%s: the iPod's disk mode stops answering under long runs of large reads, "+
				"losing queued writes; cap transfers at 32 KiB with the udev rule %s "+
				"(as /etc/udev/rules.d/73-ipod-max-sectors.rules, then replug)", what, IPodMaxSectorsRule)
		} else {
			r.line(Warn, "usb", "%s, with transfers already capped at 32 KiB: try another cable, or a "+
				"port on the computer itself rather than a hub", what)
		}
	} else if f.MaxSectors > 0 && f.MaxSectors <= cappedSectors {
		r.line(OK, "usb", "transfers capped at %d KiB; no errors since it was plugged in", f.MaxSectors/2)
	}
	return r.checks
}
