package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/BrandonDedolph/core-lib/flasher"
	"github.com/BrandonDedolph/core-lib/syncer"
)

// wfBackend is the slice of Backend these tests touch; anything else
// panics on the nil embedded interface, which is the point: a workflow that
// reaches for something unexpected fails loudly.
type wfBackend struct {
	Backend
	syncs   []syncer.Options
	plans   []*syncer.Plan
	flashes int
	prompt  string // what the fake flasher asks
	answer  string // what it was told
}

func (f *wfBackend) Sync(ctx context.Context, o syncer.Options, emit func(Event)) (*syncer.Plan, error) {
	f.syncs = append(f.syncs, o)
	if len(f.plans) == 0 {
		return &syncer.Plan{}, nil
	}
	p := f.plans[0]
	if len(f.plans) > 1 {
		f.plans = f.plans[1:]
	}
	return p, nil
}

func (f *wfBackend) Flash(ctx context.Context, file string, confirm func(string) (string, error), emit func(Event)) error {
	emit(Event{Kind: EventLog, Text: "plan: write 1 MB at 0x800\n"})
	a, err := confirm(f.prompt)
	f.answer = a
	if err != nil {
		return err
	}
	f.flashes++
	return nil
}

func (f *wfBackend) Refresh(ctx context.Context) (Device, Library, error) {
	return Device{}, Library{}, nil
}

// asker answers every question with the function's reply and keeps them.
type asker struct {
	qs    []*Question
	reply func(q *Question) string
}

func (a *asker) Ask(ctx context.Context, q *Question) (string, error) {
	a.qs = append(a.qs, q)
	return a.reply(q), nil
}

func yes(q *Question) string  { return q.YesAnswer() }
func cancel(*Question) string { return "" }
func noEmit(Event)            {}
func run(t *testing.T, task Task) error {
	t.Helper()
	return task.Run(context.Background(), noEmit)
}

// runCollect runs a task and returns the results it published, in order.
func runCollect(t *testing.T, task Task) ([]any, error) {
	t.Helper()
	var rs []any
	err := task.Run(context.Background(), func(e Event) {
		if e.Kind == EventResult {
			rs = append(rs, e.Result)
		}
	})
	return rs, err
}

var in = SyncInput{Src: "/music", Dst: "/ipod"}

// Sync and remove: a cancel at the first question runs nothing at all, and
// a cancel at the list deletes nothing.
func TestSyncAndRemoveAsksTwiceBeforeDeleting(t *testing.T) {
	f := &wfBackend{}
	a := &asker{reply: cancel}
	w := &Workflows{Backend: f, Ask: a}
	if err := run(t, w.SyncAndRemove(in)); err == nil {
		t.Fatal("a cancelled intro is not a success")
	}
	if len(f.syncs) != 0 {
		t.Fatalf("%d sync(s) after the intro was cancelled", len(f.syncs))
	}

	f = &wfBackend{plans: []*syncer.Plan{{Prune: []string{"/ipod/Music/Gone - Artist"}}}}
	n := 0
	a = &asker{reply: func(q *Question) string {
		n++
		if n == 1 {
			return q.YesAnswer()
		}
		return ""
	}}
	w = &Workflows{Backend: f, Ask: a}
	if err := run(t, w.SyncAndRemove(in)); err == nil || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Fatalf("err = %v", err)
	}
	if len(f.syncs) != 1 || !f.syncs[0].DryRun || !f.syncs[0].Prune {
		t.Fatalf("syncs = %+v, want one prune dry run", f.syncs)
	}
	if q := a.qs[1]; !q.Danger || len(q.Items) != 1 || !strings.HasPrefix(q.OK, "Delete") {
		t.Errorf("removal question = %+v", q)
	}

	f = &wfBackend{plans: []*syncer.Plan{{Prune: []string{"/ipod/Music/Gone - Artist"}}}}
	w = &Workflows{Backend: f, Ask: &asker{reply: yes}}
	rs, err := runCollect(t, w.SyncAndRemove(in))
	if err != nil {
		t.Fatal(err)
	}
	pub := 0
	for _, r := range rs {
		if _, ok := r.(ResultSyncWrote); ok {
			pub++
		}
	}
	last := f.syncs[len(f.syncs)-1]
	if last.DryRun || !last.Prune || !last.Yes {
		t.Errorf("last sync = %+v, want the real pruning one", last)
	}
	if pub != 1 {
		t.Errorf("ResultSyncWrote published %d times", pub)
	}
}

// A preview for firmware too old to read the sync is an answer-less
// question, and nothing is copied whatever the front end replies.
func TestSyncPreviewTooOldCopiesNothing(t *testing.T) {
	f := &wfBackend{plans: []*syncer.Plan{{Copy: []syncer.FileOp{{Dst: "/ipod/Music/A - B/01.flac"}}}}}
	a := &asker{reply: func(*Question) string { return "ok" }}
	w := &Workflows{Backend: f, Ask: a}
	old := in
	old.TooOld = true
	if err := run(t, w.SyncPreview(old)); err != nil {
		t.Fatal(err)
	}
	if len(f.syncs) != 1 || !f.syncs[0].DryRun {
		t.Fatalf("syncs = %+v, want the dry run only", f.syncs)
	}
	if !a.qs[0].Only {
		t.Error("the too-old preview offers a sync")
	}
}

// The write gate: untested hardware and a flasher asking about another
// disk are refused before any question; the answer is the device path.
func TestConfirmWriteGate(t *testing.T) {
	dev := Device{Found: true, Path: "/dev/sdz", Tested: true}
	for _, c := range []struct {
		name   string
		dev    Device
		prompt string
		reply  func(*Question) string
		ok     bool
	}{
		{"yes", dev, flasher.ConfirmPrompt("/dev/sdz"), yes, true},
		{"cancel", dev, flasher.ConfirmPrompt("/dev/sdz"), cancel, false},
		{"wrong answer", dev, flasher.ConfirmPrompt("/dev/sdz"), func(*Question) string { return "ok" }, false},
		{"other disk", dev, flasher.ConfirmPrompt("/dev/sda"), yes, false},
		{"untested", Device{Found: true, Path: "/dev/sdz"}, flasher.ConfirmPrompt("/dev/sdz"), yes, false},
		{"unknown prompt", dev, "type something", yes, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &wfBackend{prompt: c.prompt}
			a := &asker{reply: c.reply}
			w := &Workflows{Backend: f, Ask: a}
			err := run(t, w.Flash(WriteGate{Dev: c.dev}, "/tmp/core.ipod"))
			if c.ok != (err == nil) || c.ok != (f.flashes == 1) {
				t.Fatalf("err = %v, flashes = %d", err, f.flashes)
			}
			if (c.name == "other disk" || c.name == "untested") && len(a.qs) != 0 {
				t.Error("asked about a write that must be refused")
			}
			if c.ok {
				q := a.qs[0]
				if q.Kind != AskWrite || q.Want != "/dev/sdz" || !strings.Contains(q.Plan, "0x800") {
					t.Errorf("question = %+v", q)
				}
			}
		})
	}
}

// What follows a job is decided once: a sync that wrote, with eject on,
// refreshes then ejects; a cancelled one only refreshes.
func TestSequencerAfterSync(t *testing.T) {
	var q Sequencer
	st := &State{}
	cfg := Config{EjectAfterSync: true}
	q.Apply(st, &cfg, ResultSyncWrote{}, time.Now())
	got := q.AfterJob(st, cfg, Event{Kind: EventDone, Job: JobSync})
	if len(got) != 2 || got[0] != NextRefresh || got[1] != NextEject {
		t.Errorf("after a sync that wrote: %v", got)
	}
	got = q.AfterJob(st, cfg, Event{Kind: EventDone, Job: JobSync})
	if len(got) != 1 || got[0] != NextRefresh {
		t.Errorf("after a preview closed: %v", got)
	}
}

// A refresh that finds an iPod with a music folder set starts the scan and
// the plan, and asks GitHub once per launch.
func TestSequencerAfterRefresh(t *testing.T) {
	var q Sequencer
	st := &State{Source: "/music", Device: Device{Found: true, Volume: "/ipod"}}
	got := q.AfterJob(st, Config{}, Event{Kind: EventDone, Job: JobRefresh})
	want := []Next{NextInspect, NextDryRun, NextLaunchCheck}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if again := q.AfterJob(st, Config{}, Event{Kind: EventDone, Job: JobRefresh}); len(again) != 2 {
		t.Errorf("second refresh: %v (the launch check is once)", again)
	}
}

// A rename keeps the name the person typed (for the config) apart from
// the label the volume got, and does not read the device back.
func TestRenameKeepsTheFriendlyName(t *testing.T) {
	w := &Workflows{Backend: &renameBackend{}}
	rs, err := runCollect(t, w.Rename("/ipod", "SER1", "Brandon's iPod"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 {
		t.Fatalf("results = %#v", rs)
	}
	r := rs[0].(ResultRenamed)
	if r.Name != "Brandon's iPod" || r.Label != "BRANDONS IP" || r.Serial != "SER1" {
		t.Errorf("result = %+v", r)
	}
	st, cfg := &State{}, &Config{}
	var q Sequencer
	if next := q.Apply(st, cfg, r, time.Now()); len(next) != 1 || next[0] != NextSaveConfig {
		t.Errorf("next = %v", next)
	}
	if st.Device.Name != "Brandon's iPod" || cfg.NameFor("SER1") != "Brandon's iPod" {
		t.Errorf("name in state %q, in config %q", st.Device.Name, cfg.NameFor("SER1"))
	}
	if w.Rename("", "SER1", "x").Run != nil {
		t.Error("a rename with no volume is a task")
	}
}

type renameBackend struct{ Backend }

func (renameBackend) Rename(ctx context.Context, vol, name string) (string, error) {
	return "BRANDONS IP", nil
}

// Results and the Done of their job arrive in order on one channel, so the
// Sequencer sees ResultSyncWrote before it decides whether to eject.
func TestEventOrderEjectsAfterSync(t *testing.T) {
	r := NewRunner()
	if err := r.Start(JobSync, func(ctx context.Context, emit func(Event)) error {
		publish(emit, ResultSyncWrote{})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var q Sequencer
	st, cfg := &State{}, &Config{EjectAfterSync: true}
	var next []Next
	for e := range r.Events() {
		next = append(next, q.Event(st, cfg, e, time.Now())...)
		if e.Kind == EventDone {
			break
		}
	}
	if len(next) != 2 || next[1] != NextEject {
		t.Errorf("next = %v", next)
	}
}

type appBackend struct {
	Backend
	updated []string
}

func (b *appBackend) UpdateApp(_ context.Context, tag string, _ func(Event)) (string, error) {
	b.updated = append(b.updated, tag)
	return "/opt/core/new-binary", nil
}

func TestUpdateAppAsksThenHandsBackTheNewFile(t *testing.T) {
	if task := (&Workflows{}).UpdateApp(""); task.Run != nil {
		t.Fatal("an update with no tag should not run")
	}
	be := &appBackend{}
	w := &Workflows{Backend: be, Ask: &asker{reply: cancel}}
	if rs, err := runCollect(t, w.UpdateApp("v9.9.9")); err != nil || len(rs) != 0 || len(be.updated) != 0 {
		t.Fatalf("cancelled: err %v, results %v, downloads %v", err, rs, be.updated)
	}
	w.Ask = &asker{reply: yes}
	rs, err := runCollect(t, w.UpdateApp("v9.9.9"))
	if err != nil {
		t.Fatal(err)
	}
	want := ResultAppUpdated{Tag: "v9.9.9", Exe: "/opt/core/new-binary"}
	if len(rs) != 1 || rs[0] != want {
		t.Fatalf("results %v, want %v", rs, want)
	}
	st := &State{NewerApp: "v9.9.9"}
	var seq Sequencer
	seq.Apply(st, &Config{}, rs[0], time.Now())
	if st.Relaunch != want.Exe || st.NewerApp != "" {
		t.Errorf("after apply: Relaunch %q NewerApp %q", st.Relaunch, st.NewerApp)
	}
}
