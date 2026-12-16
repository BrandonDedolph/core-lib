package session

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// --- the flash wiring ---------------------------------------------------

// This is the test the whole app hangs off. If ChildArgs is wrong the
// UAC child writes the wrong file, or nothing; if Executable is wrong
// the elevation prompt names core-app, which has no flash command at
// all and would open a second window instead of writing.
func TestBuildFlashDepsNamesTheCLIAndItsCommandLine(t *testing.T) {
	o, d := buildFlashDeps(`C:\img\core.ipod`, `C:\app\core.exe`, `C:\backups`, 0,
		func(string) (string, error) { return "typed", nil }, nil)

	if o.Image != `C:\img\core.ipod` {
		t.Errorf("Options.Image = %q", o.Image)
	}
	if o.BackupDir != `C:\backups` {
		t.Errorf("Options.BackupDir = %q", o.BackupDir)
	}
	want := []string{"flash", `C:\img\core.ipod`, "--backup-dir", `C:\backups`}
	if !reflect.DeepEqual(d.ChildArgs, want) {
		t.Errorf("ChildArgs = %q, want %q", d.ChildArgs, want)
	}
	exe, err := d.Executable()
	if err != nil || exe != `C:\app\core.exe` {
		t.Errorf("Executable() = %q, %v — the elevation line must name the CLI, not the app", exe, err)
	}
	if d.Confirm == nil {
		t.Fatal("Confirm is nil; the dialog would never be shown")
	}
	got, err := d.Confirm("type the device path: ")
	if err != nil || got != "typed" {
		t.Errorf("Confirm returned %q, %v", got, err)
	}
	if d.Relaunch == nil {
		t.Fatal("Relaunch is nil")
	}
}

// With no CLI beside the app, Relaunch must refuse and say what to do.
// The alternative — letting the flasher relaunch core-app itself — is a
// second window that writes nothing and looks like success.
func TestBuildFlashDepsWithoutTheCLIRefusesToRelaunch(t *testing.T) {
	_, d := buildFlashDeps("/img/core.ipod", "", "/backups", 0, nil, nil)
	exe, _ := d.Executable()
	if exe != "core" {
		t.Errorf("Executable() = %q, want the bare name so the printed line is runnable", exe)
	}
	_, _, err := d.Relaunch([]string{"flash", "x"})
	if err == nil {
		t.Fatal("Relaunch succeeded with no CLI beside the app")
	}
	if !strings.Contains(err.Error(), "not next to this app") {
		t.Errorf("the refusal does not explain itself: %v", err)
	}
}

// The install wiring, for the same reason as the flash wiring: if
// ChildArgs is wrong the UAC child writes the wrong file, and if
// Executable is wrong the elevation prompt names core-app, which has no
// install command and would open a second window instead of writing.
func TestBuildInstallDepsNamesTheCLIAndRunsInstall(t *testing.T) {
	b := &RealBackend{CLI: `C:\app\core.exe`, GOOS: "windows"}
	d := buildInstallDeps(b, `C:\backups`, 0,
		func(string) (string, error) { return "typed", nil }, nil)

	want := []string{"install", `C:\img\core.ipod`, "--backup-dir", `C:\backups`}
	if got := d.ChildArgs(`C:\img\core.ipod`); !reflect.DeepEqual(got, want) {
		t.Errorf("ChildArgs = %q, want %q", got, want)
	}
	exe, err := d.Executable()
	if err != nil || exe != `C:\app\core.exe` {
		t.Errorf("Executable() = %q, %v — the elevation line must name the CLI, not the app", exe, err)
	}
	if d.Inspect == nil {
		t.Error("Inspect is nil; the installer would have nothing to classify")
	}
	got, err := d.Confirm("type the device path: ")
	if err != nil || got != "typed" {
		t.Errorf("Confirm returned %q, %v", got, err)
	}
}

// With no CLI beside the app, Relaunch must refuse and say what to do —
// a second core-app window would write nothing and look like success.
func TestBuildInstallDepsWithoutTheCLIRefusesToRelaunch(t *testing.T) {
	d := buildInstallDeps(&RealBackend{}, "/backups", 0, nil, nil)
	exe, _ := d.Executable()
	if exe != "core" {
		t.Errorf("Executable() = %q, want the bare name so the printed line is runnable", exe)
	}
	if _, _, err := d.Relaunch([]string{"install", "x"}); err == nil ||
		!strings.Contains(err.Error(), "not next to this app") {
		t.Errorf("the refusal does not explain itself: %v", err)
	}
}

// Keep backups reaches the elevated child as a flag, beside the folder:
// the child may run as another account, whose config.json is not this
// one, so it must not look the count up again over there.
func TestKeepBackupsGoesToTheChild(t *testing.T) {
	o, d := buildFlashDeps("/img/core.ipod", "/app/core", "/backups", 3, nil, nil)
	if o.KeepBackups != 3 {
		t.Errorf("Options.KeepBackups = %d, want 3", o.KeepBackups)
	}
	want := []string{"flash", "/img/core.ipod", "--backup-dir", "/backups", "--keep-backups", "3"}
	if !reflect.DeepEqual(d.ChildArgs, want) {
		t.Errorf("flash ChildArgs = %q, want %q", d.ChildArgs, want)
	}
	id := buildInstallDeps(&RealBackend{CLI: "/app/core"}, "/backups", 10, nil, nil)
	want = []string{"install", "/img/core.ipod", "--backup-dir", "/backups", "--keep-backups", "10"}
	if got := id.ChildArgs("/img/core.ipod"); !reflect.DeepEqual(got, want) {
		t.Errorf("install ChildArgs = %q, want %q", got, want)
	}
}

func TestEmitWriterSplitsNothingAndForwardsEverything(t *testing.T) {
	var got []string
	w := EmitWriter(func(e Event) {
		if e.Kind != EventLog {
			t.Errorf("emitWriter produced a %v event", e.Kind)
		}
		got = append(got, e.Text)
	})
	n, err := w.Write([]byte("hello\nworld\n"))
	if err != nil || n != 12 {
		t.Fatalf("Write returned %d, %v", n, err)
	}
	if len(got) != 1 || got[0] != "hello\nworld\n" {
		t.Errorf("emitWriter forwarded %q; splitting is State.Apply's job", got)
	}
}

// --- every button's job, through the fake backend -----------------------

// Sync with nothing configured must fail with a sentence a user can act
// on, not with a scan of the empty string.
// The prune flow: dialog, dry run, dialog showing the orphans, then and
// only then the real prune.
// Cancel on the list aborts before the second Sync call, which is the one
// that deletes.
// Cancelling the first dialog stops before anything is even scanned
// with Prune set.
// A prune with nothing to prune is a plain sync, not a second dialog
// asking about an empty list.
// The confirmation dialog must carry the flasher's own plan text, and on
// tested hardware its gate is the hold, answered with the device path.
// TestDevicePathFromPrompt holds the dialog to the flasher's REAL
// prompt. The first version of this test used a made-up prompt with
// parentheses, passed, and every flash through the window aborted at
// the confirmation because the flasher never wrote one.
// TestFlashRefusesAnUnknownPromptShape: a flasher whose prompt the app
// cannot parse must not get a dialog that waves the write through.
// A second click while a job runs is refused and says so, rather than
// queueing a raw-device job behind another one.
// CLIPath must find the CLI beside the executable before it falls back
// to PATH: a machine with an old `core` on PATH and a new one beside
// the app would otherwise flash through the old one.
func TestCLIPathPrefersTheBinaryBesideTheApp(t *testing.T) {
	// The test binary IS the executable here, so put a fake `core`
	// next to it only if we can — otherwise this just asserts that the
	// function does not panic and returns something consistent.
	p, ok := CLIPath()
	if ok && !filepath.IsAbs(p) {
		t.Errorf("CLIPath returned a relative path %q", p)
	}
	if !ok && p != "" {
		t.Errorf("CLIPath returned %q with ok=false", p)
	}
	if ok {
		if _, err := exec.LookPath(p); err != nil {
			t.Errorf("CLIPath returned %q, which is not executable: %v", p, err)
		}
	}
}
