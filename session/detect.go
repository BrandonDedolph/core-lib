package session

import (
	"strings"
	"sync"
	"time"

	"github.com/BrandonDedolph/core-lib/disk"
)

// DetectInterval is how often the poll looks.
const DetectInterval = 2 * time.Second

// DetectNews is one poll's verdict, handed to the UI goroutine.
type DetectNews struct {
	// found reports whether there is at least one iPod attached now.
	Found bool
	// err is the one-line reason there is none, when there is one to
	// give (a raw open denied for want of Administrator, say).
	Err string
}

// Detector remembers what the last poll saw, so a poll that finds the
// same iPod as the last one is silent. Without it every tick would
// start a Refresh and the log would be a list of the same device twice
// a second.
type Detector struct {
	mu   sync.Mutex
	last string
	seen bool
}

// Change records key and reports whether it differs from the last one.
func (d *Detector) Change(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen && d.last == key {
		return false
	}
	d.last, d.seen = key, true
	return true
}

// Forget drops the memory, so the next poll publishes whatever it finds.
// The UI goroutine calls it when it could not act on the news — a job
// started between the poll and the frame — because the alternative is a
// window that has decided an iPod is attached and never says so.
func (d *Detector) Forget() {
	d.mu.Lock()
	d.last, d.seen = "", false
	d.mu.Unlock()
}

// DetectKey is the identity of a found set: path and serial per device,
// in the order FindIPods returned them, or the error when there is
// nothing. Path alone would miss two iPods swapped between ports;
// serial alone would miss a device that moved from one path to another
// while keeping the same one (a re-enumeration), which is exactly the
// moment a Refresh is needed.
func DetectKey(pods []disk.IPod, err error) string {
	if len(pods) == 0 {
		if err != nil {
			return "err:" + err.Error()
		}
		return "none"
	}
	var b strings.Builder
	for _, p := range pods {
		b.WriteString(p.Disk.Path)
		b.WriteByte('|')
		b.WriteString(p.Disk.Serial)
		b.WriteByte(';')
	}
	return b.String()
}
