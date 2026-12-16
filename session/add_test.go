package session

import (
	"strings"
	"testing"

	"github.com/BrandonDedolph/core-lib/library"
	"github.com/BrandonDedolph/core-lib/syncer"
)

// addPlan is an Add's dry run: one new album of two tracks, one folder
// left out, three albums already on the iPod.
func addPlan() *syncer.Plan {
	scan := &library.Scan{
		Albums: []library.Album{{SrcDir: "/dl/Green (2024)", DeviceFolder: "Artist C - Green",
			DisplayFolder: "Artist C - Green", Tracks: []library.Track{{SrcPath: "/dl/Green (2024)/a.flac"}, {SrcPath: "/dl/Green (2024)/b.flac"}}}},
		Skipped: []string{"/dl/rip (the folder is not named \"Artist - Album\" and the tracks carry no album tags)"},
	}
	return &syncer.Plan{Albums: 1, Tracks: 2, Kept: 3, Scan: scan,
		Copy: []syncer.FileOp{
			{Src: "/dl/Green (2024)/a.flac", Album: "Artist C - Green", Size: 1 << 20},
			{Src: "/dl/Green (2024)/b.flac", Album: "Artist C - Green", Size: 1 << 20},
		}, CopyBytes: 2 << 20}
}

func TestAddToIPodAsksThenCopiesBesideWhatIsThere(t *testing.T) {
	if (&Workflows{}).AddToIPod(AddInput{Dst: "/ipod"}).Run != nil {
		t.Error("an add with no folders runs")
	}
	if (&Workflows{}).AddToIPod(AddInput{Folders: []string{"/dl"}}).Run != nil {
		t.Error("an add with no iPod runs")
	}
	be := &wfBackend{plans: []*syncer.Plan{addPlan(), addPlan()}}
	ask := &asker{reply: cancel}
	w := &Workflows{Backend: be, Ask: ask}
	in := AddInput{Folders: []string{"/dl/Green (2024)", "/dl/rip"}, Dst: "/ipod",
		Settings: SyncSettings{Playlists: "/home/me/Playlists"}}

	if err := run(t, w.AddToIPod(in)); err != nil {
		t.Fatal(err)
	}
	if len(be.syncs) != 1 || !be.syncs[0].DryRun {
		t.Fatalf("cancelled: %d syncs, want the one dry run", len(be.syncs))
	}
	q := ask.qs[0]
	if q.Title != "Add 1 album to the iPod?" || q.Kind != AskConfirm || q.Danger {
		t.Errorf("question %q kind %v danger %v", q.Title, q.Kind, q.Danger)
	}
	card := ""
	for _, r := range q.Card {
		card += r.Label + "=" + r.Value + "\n"
	}
	for _, want := range []string{"Left out=/dl/rip", "Already on the iPod=3 albums — stay as they are"} {
		if !strings.Contains(card, want) {
			t.Errorf("the card lacks %q:\n%s", want, card)
		}
	}

	ask.reply = yes
	be.plans = []*syncer.Plan{addPlan(), addPlan()}
	be.syncs = nil
	rs, err := runCollect(t, w.AddToIPod(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(be.syncs) != 2 || be.syncs[1].DryRun {
		t.Fatalf("yes: %d syncs", len(be.syncs))
	}
	o := be.syncs[1]
	if !o.Add || o.Prune || o.Playlists != "" || o.Src != "" || strings.Join(o.Folders, "|") != "/dl/Green (2024)|/dl/rip" {
		t.Errorf("the add ran with %+v", o)
	}
	wrote := false
	for _, r := range rs {
		if _, ok := r.(ResultSyncWrote); ok {
			wrote = true
		}
		if _, ok := r.(ResultPlan); ok {
			t.Error("an add published its plan as the music folder's")
		}
	}
	if !wrote {
		t.Error("no ResultSyncWrote, so an eject-after-sync would not follow")
	}
}

func TestAddQuestionRefusals(t *testing.T) {
	p := addPlan()
	if q := AddQuestion(p, AlbumsFromPlan(p), 1<<20); !q.Only || !strings.Contains(q.Title, "space") {
		t.Errorf("2 MiB into 1 MiB free: %q only=%v", q.Title, q.Only)
	}
	p.Copy, p.CopyBytes = nil, 0
	if q := AddQuestion(p, AlbumsFromPlan(p), 0); !q.Only || q.Title != "Nothing to add" {
		t.Errorf("nothing new: %q only=%v", q.Title, q.Only)
	}
}
