# core-lib

The shared host-side engine for [Core](https://github.com/BrandonDedolph/core-firmware), the
from-scratch iPod Video 5G/5.5G firmware. Every front end links it directly:

- `core` (the command line), in this repository: `go build ./cmd/core`
- [core-desktop-app](https://github.com/BrandonDedolph/core-desktop-app): `core-app` (the window)
- [core-tui](https://github.com/BrandonDedolph/core-tui): `core-tui` (the terminal UI)

Change behaviour here once and every front end gets it.

| package | what it is |
|---|---|
| `disk` | the only package that opens a raw block device: enumerate, aligned I/O, elevation, iPod identification |
| `fwpart`, `firmware` | the firmware partition model and the `.ipod` transport format (reads and plans only) |
| `flasher`, `installer` | the write sequence and the install sequence, every OS call injectable |
| `syncer` | the sync plan and the copy, `CORELIB.IDX` last |
| `library`, `cidx`, `coreart`, `devicefs` | the files the firmware reads, byte-identical to its oracles |
| `organizer`, `librarian` | the music folder: scan, fix, journal, undo |
| `flac`, `id3` | tag readers and writers |
| `artfetch`, `ghrelease`, `selfupdate` | cover art, GitHub releases, self-update |
| `doctor`, `eject`, `player` | read-only checks, safe eject, the preview player |
| `version` | build stamp plus `Product`/`Repo` (who is running, and where its updates come from) |
| `session` | the model, jobs and workflows every front end drives |
| `cli`, `cmd/core` | `core`, the command line: one subcommand per job, and the elevated helper for writes |

The safety checklist for the write path is in `fwpart/doc.go`.

## Develop

Go 1.22.10. `go test -tags noaudio ./...` never opens an audio device.

To change core-lib and a front end together, check both out side by side and use a workspace
(`go.work` in the parent directory: `go work init ./core-lib ./core-desktop-app ./core-tui`).
