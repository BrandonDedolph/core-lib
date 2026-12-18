# Changelog — core-lib

core-lib is a Go module; a release is a `vX.Y.Z` tag plus these notes on its GitHub release.
Front ends pin it in their `go.mod` (`go get github.com/BrandonDedolph/core-lib@vX.Y.Z`), so every
release says what a front end has to change, if anything, under **For front ends**.

While the version is `v0.x`, a minor release may change the API; the notes say how.

## v0.1.0 — unreleased

The first release: the host side of Core, lifted out of core-desktop-app (where it was
`internal/`, history kept) so that core-desktop-app and core-tui run the same code.

- **The packages.** `disk`, `fwpart`, `firmware`, `flasher`, `installer`, `syncer`, `library`,
  `cidx`, `coreart`, `devicefs`, `organizer`, `librarian`, `flac`, `id3`, `artfetch`, `ghrelease`,
  `selfupdate`, `doctor`, `eject`, `player`, `testutil` and `version`, unchanged in behaviour.
- **`session`**: what a front end is, minus the drawing. The model (`State`, `Event`), the
  one-job-at-a-time `Runner`, the `Backend` with `RealBackend` over the packages above, and
  `Workflows` — every job a button starts (Refresh, sync with its preview, Sync and remove, Update,
  Flash, Install, Backup, Eject, Rename, the library scan, Fix, Undo and updating the program
  itself) — asking its questions
  through an `Asker`. `Sequencer` folds results into the model and says what runs next.
- **The `core` command line lives here** (`cmd/core`, the `cli` package, history kept): it is
  the engine's own front end and the helper the window and the terminal run for an elevated
  write. Each release carries `core-<os>-<arch>` with a `.sha256`; core-desktop-app keeps
  shipping a `core` beside `core-app`, built from the core-lib version it pins.
- **The write gate is shared.** The identity card, the check that the flasher is asking about the
  iPod that was identified, and the refusal of untested hardware are decided in `session`, once.
- **Self-update knows which pair it is in.** A front end updates itself and the `core` beside it;
  a bundled `core` updates itself and the front end it was built for (`version.Product`:
  core-app or core-tui); the standalone `core` from this repository updates only itself.
- **Add to iPod** (`session.Workflows.AddToIPod`, `syncer.Options.Add`, `core sync --add
  FOLDER...`): a few new albums onto the iPod without a library on the computer.
  - The picked folders are copied beside what is there.
  - Every album the iPod already lists keeps its index records, byte for byte.
  - It never removes anything, and it leaves playlists alone.
  - A folder not named "Artist - Album" is named from its tags.
  - It refuses an iPod with music but no index, where a partial index would hide the rest.
- **Add to iPod names albums from their tags, and leaves out what the iPod can't play.**
  - It used to read a folder name with " - " as this library's "Album - Artist". Downloads are
    usually "Artist - Album", so "John Mayer - Continuum (2006)" went onto the iPod with
    "Continuum (2006)" as the artist. The album and album artist (or artist) tags now decide,
    and an album without them is left out, with the reason.
  - An album with songs the firmware can't play (`library.Unplayable`: rates other than 22.05,
    24, 32, 44.1 and 48 kHz, more than two channels, 32-bit FLAC) is left out of an add, with
    the reason. A mirror sync still copies it and warns.
- **Sync progress by bytes, per file.** `syncer.EventFile` announces each file before it is
  copied, with the bytes done of the whole copy; session turns it into the progress fraction.
  A sync of one or two big albums used to sit at 0% until an album finished.
- **Update never goes backwards.** A development build past the latest release
  (`v0.4.1-9-g…`) used to be offered that release as an "update", which would have been a
  downgrade. `fwpart.CompareVersionText` orders installed firmware against a tag, and
  `State.UpdateAvailable`, the new `State.FirmwareAhead` and `core update` all use it.
  `--tag` still writes a named release on purpose.
- **The sync preview says what happens to albums not in the folder.** Their files stay, but the
  rebuilt index leaves them out, so the iPod stops listing them. It used to say they "stay".
- **Firmware writes off Windows can run under sudo** (`flasher.Deps.Sudo`,
  `RealBackend.Sudo`). A front end that owns a terminal runs the elevated `core` itself,
  after the typed confirmation. Without one, the error still carries the line to run.
- **CI runs the firmware-parity tests** against core-firmware's `main`, and a skip is a failure.
  The library caps test reads `core/app/library.h`, where the firmware keeps them now.

**For front ends:** set `version.Product` and `version.Repo` before anything reads them (an
`init()` in a package your `main` links); they name you in the cover-art User-Agent and say which
repository your own updates come from. Stamp the `core` you bundle the same way
(`-X github.com/BrandonDedolph/core-lib/version.Product=<you> -X …version.Repo=<owner/repo>`),
and publish it in your releases as `core-<os>-<arch>` beside `<you>-<os>-<arch>`, each with a
`.sha256`: that is what both programs' self-update looks for.
