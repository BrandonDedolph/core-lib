// SPDX-License-Identifier: Apache-2.0

//go:build linux

package doctor

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// kernelLog is the kernel's messages since boot. A variable so the tests can
// hand in a log instead of reading this machine's.
var kernelLog = func() (string, error) {
	out, err := exec.Command("journalctl", "-k", "-b", "-o", "cat", "--no-pager", "-q").Output()
	if err == nil && len(out) > 0 {
		return string(out), nil
	}
	// No journal (or not allowed to read it): dmesg, which may be
	// restricted too, in which case there is nothing to check.
	out, err = exec.Command("dmesg").Output()
	return string(out), err
}

// sysRoot is /sys and /proc's parent, for the tests.
var sysRoot = "/"

// connectionChecks finds the block device the volume is mounted from and
// reads what the kernel said about it.
func connectionChecks(volume string) []Check {
	part := mountSource(volume)
	if part == "" {
		return nil
	}
	disk := parentDisk(part)
	if disk == "" {
		return nil
	}
	log, err := kernelLog()
	if err != nil && log == "" {
		return nil
	}
	f := usbFacts{Partition: part, Disk: disk, Log: log}
	if b, err := os.ReadFile(filepath.Join(sysRoot, "sys", "block", disk, "device", "max_sectors")); err == nil {
		f.MaxSectors, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	return usbChecks(f)
}

// mountSource is the device name ("sdb2") the volume is mounted from, from
// /proc/self/mountinfo, or "" when it is not a /dev block device.
func mountSource(volume string) string {
	fh, err := os.Open(filepath.Join(sysRoot, "proc", "self", "mountinfo"))
	if err != nil {
		return ""
	}
	defer fh.Close()
	want := filepath.Clean(volume)
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		// id parent major:minor root mountpoint options... - fstype source superopts
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 || unescapeMount(fields[4]) != want {
			continue
		}
		for i, x := range fields {
			if x == "-" && i+2 < len(fields) {
				if src := fields[i+2]; strings.HasPrefix(src, "/dev/") {
					return filepath.Base(src)
				}
			}
		}
	}
	return ""
}

// unescapeMount undoes mountinfo's octal escapes ("\040" for a space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// parentDisk is the whole disk a partition is on ("sdb2" -> "sdb"), from
// sysfs; a whole disk is its own.
func parentDisk(part string) string {
	link, err := filepath.EvalSymlinks(filepath.Join(sysRoot, "sys", "class", "block", part))
	if err != nil {
		return ""
	}
	if _, err := os.Stat(filepath.Join(link, "partition")); err == nil {
		return filepath.Base(filepath.Dir(link))
	}
	return part
}
