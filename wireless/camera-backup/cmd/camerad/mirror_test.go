package main

import (
	"bufio"
	"camera-backup/archive"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMirrorRequiresIdenticalContent(t *testing.T) {
	a := &archive.Summary{Files: 1, Entries: []archive.Entry{{ID: "id", Digest: "one", State: "missing"}}}
	b := &archive.Summary{Files: 1, Entries: []archive.Entry{{ID: "id", Digest: "two", State: "verified"}}, Stamps: map[string]bool{"id": true}}
	if mergeReports(a, b) != archive.ErrChanged {
		t.Fatal("accepted changed content")
	}
	b.Entries[0].Digest = "one"
	if mergeReports(a, b) != nil || b.Stamps["id"] || b.Pending != 1 || b.Entries[0].State != "missing" {
		t.Fatal("masked a missing copy")
	}
}

// Explicit integration test using a dedicated, randomly named test folder.
// A compiled test binary reads credentials on stdin only.
func TestLiveTwoFolders(t *testing.T) {
	if os.Getenv("ACTION5_MIRROR_TEST") != "1" {
		t.Skip("requires test share")
	}
	input := bufio.NewScanner(os.Stdin)
	read := func() string {
		if !input.Scan() {
			t.Fatal("missing test input")
		}
		return input.Text()
	}
	host, share, user, pw := read(), read(), read(), read()
	folder := "Action5Pro-Mirror-Test-" + id()
	s := Settings{Host: host, Share: share, User: user, Password: pw, Path: folder + "/A", SSID: "local", MirrorHost: host, MirrorShare: share, MirrorUser: user, MirrorPassword: pw, MirrorPath: folder + "/B"}
	src := os.Getenv("ACTION5_CLIP")
	st, e := os.Stat(filepath.Join(src, "test.mp4"))
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cfg := profile{Settings: s, Revision: "test"}
	run := func(mode string) (archive.Progress, error) {
		var final archive.Progress
		err := runDestinations(ctx, cfg, "local", mode, func(v archive.Progress) { final = v }, func(s Settings, _ string, t archive.Target, report func(archive.Progress)) error {
			return archive.RunSources(ctx, []archive.Source{{Root: src}}, s.Path, archive.Options{Audit: mode == "audit"}, t, report)
		})
		return final, err
	}
	t.Log(folder)
	p, e := run("start")
	if e != nil || p.Sent != 2*st.Size() {
		t.Fatal(e, p.Sent)
	}
	p, e = run("audit")
	if e != nil || p.Verified != 1 {
		t.Fatal(e)
	}
	remove := func(n string) {
		if e := s.connect(ctx, func(t archive.Target) error { return t.Remove(folder + n) }); e != nil {
			t.Fatal(e)
		}
	}
	remove("/A/test.mp4")
	p, e = run("audit")
	if !errors.Is(e, archive.ErrVerify) || p.Verified != 0 || p.Snapshot == nil || p.Snapshot.Pending != 1 {
		t.Fatal(e)
	}
	p, e = run("start")
	if e != nil || p.Sent != st.Size() {
		t.Fatal(e)
	}
	t.Log("mirror bytes", st.Size()*2, "repair bytes", p.Sent)
	for _, n := range []string{"/A/test.mp4", "/B/test.mp4", "/A", "/B", ""} {
		remove(n)
	}
}

func TestRoutedWifiInvalidatesPreviousDestination(t *testing.T) {
	for _, tc := range []struct {
		name, before, after, mirror string
		changed                     bool
	}{
		{"main to secondary", "home", "studio", "studio", true},
		{"secondary to main", "studio", "home", "studio", true},
		{"same target", "home", "office", "studio", false},
		{"both destinations", "home", "studio", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := controller{
				cfg:  profile{Settings: Settings{MirrorHost: "example", MirrorSSID: tc.mirror}},
				wifi: wireless{current: accessPoint{name: tc.before}}, current: progress{phase: "verified"},
				dash:       dashboard{Scanned: true, Free: 123, LastCheck: 12},
				controlKey: "old", ticket: ticket{code: "test-only"},
				powerAt: time.Now(), rescan: make(chan struct{}, 1),
				catalog: []archive.Entry{{ID: "old"}}, fullReport: []archive.Entry{{ID: "old"}},
				issues: map[string]string{"file": "missing"}, index: map[string]bool{"old": true},
			}
			c.observeWifi(accessPoint{name: tc.after}, "192.0.2.1", "sta")
			if c.wifi.current.name != tc.after {
				t.Fatal("network not updated")
			}
			for k, changed := range map[string]bool{
				"pending": !c.dash.Scanned, "space": c.dash.Free == -1 && c.dash.LastCheck == 0,
				"confirmation": c.ticket.code == "", "catalog": c.catalog == nil,
				"receipts": c.index == nil, "issues": c.issues == nil, "report": c.fullReport == nil,
				"state": c.current.phase == "idle", "action": c.controlKey != "old",
				"shutdown": c.powerAt.IsZero(), "rescan": len(c.rescan) == 1,
			} {
				if changed != tc.changed {
					t.Errorf("%s invalidated=%v, want %v", k, changed, tc.changed)
				}
			}
		})
	}
}

func TestRoutedDashboardRejectsUnattributedCache(t *testing.T) {
	c := controller{dir: t.TempDir(), cfg: profile{Settings: Settings{MirrorHost: "example", MirrorSSID: "studio"}, Revision: "r"}}
	if err := save(filepath.Join(c.dir, "index.json"), cache{Flat: true, Revision: "r", Free: 123, Stamps: map[string]bool{"other": true}}); err != nil {
		t.Fatal(err)
	}
	c.loadDashboard()
	if c.dash.Free != -1 || c.index != nil {
		t.Fatal("restored a different destination's space or receipts")
	}
}

func TestSpeedTargetsCurrentRoute(t *testing.T) {
	s := sample()
	s.Protocol, s.Port = "dav", 8443
	s.MirrorHost, s.MirrorShare, s.MirrorPath = "192.168.1.12", "two", "other"
	s.MirrorUser, s.MirrorPassword = "other-user", "fixture-only"
	if s.speedTarget("studio") != s {
		t.Fatal("simultaneous targets must test only the primary")
	}
	s.MirrorSSID = "studio"
	if s.speedTarget(s.SSID) != s {
		t.Fatal("primary network changed target")
	}
	got := s.speedTarget("studio")
	if got.Host != s.MirrorHost || got.Share != s.MirrorShare || got.Path != s.MirrorPath ||
		got.User != s.MirrorUser || got.Password != s.MirrorPassword || got.Protocol != "" || got.Port != 0 || got.validate() != nil {
		t.Fatal("test must use the same SMB endpoint as backup")
	}
}
