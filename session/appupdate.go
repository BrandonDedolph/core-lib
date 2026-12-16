package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/BrandonDedolph/core-lib/ghrelease"
	"github.com/BrandonDedolph/core-lib/selfupdate"
	"github.com/BrandonDedolph/core-lib/version"
)

// The program's own update: the release's binaries for this computer,
// checked against their .sha256, swapped in, relaunched.

// UpdateApp downloads, verifies and swaps in the app release tag: this
// program and the core beside it. It returns the program's path, read
// before the swap, for RelaunchApp.
func (b *RealBackend) UpdateApp(ctx context.Context, tag string, emit func(Event)) (string, error) {
	repo := b.AppRepo
	if repo == "" {
		repo = ghrelease.AppRepo()
	}
	goos := b.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	exe, err := selfupdate.Executable()
	if err != nil {
		return "", fmt.Errorf("finding this program's own file: %w", err)
	}
	c := b.releaseClient()
	rel, err := c.ByTag(ctx, repo, tag)
	if err != nil {
		return "", err
	}
	targets := selfupdate.Targets(goos, exe, version.Product)
	last := -1
	upd := &selfupdate.Updater{
		Client: c, GOOS: goos,
		Log: func(s string) { emit(Event{Kind: EventLog, Text: s}) },
		Progress: func(name string, done, total int64) {
			if total <= 0 {
				return
			}
			pct := int(done * 100 / total)
			if pct == last {
				return
			}
			last = pct
			emit(Event{Kind: EventProgress, Text: "downloading " + name, Pct: float32(done) / float32(total)})
		},
	}
	fetched, err := upd.Fetch(ctx, rel, targets)
	if err != nil {
		if errors.Is(err, selfupdate.ErrNotWritable) && rel.URL != "" {
			err = fmt.Errorf("%w; the release is at %s", err, rel.URL)
		}
		return "", err
	}
	emit(Event{Kind: EventProgress, Text: "replacing the programs in " + filepath.Dir(exe), Pct: -1})
	if err := selfupdate.SwapAll(goos, fetched); err != nil {
		return "", err
	}
	return exe, nil
}

// RelaunchApp starts the new program with this one's arguments and ends
// this process.
func (b *RealBackend) RelaunchApp(exe string) error {
	return selfupdate.Relaunch(exe, os.Args[1:])
}
