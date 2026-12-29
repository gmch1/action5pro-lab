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
