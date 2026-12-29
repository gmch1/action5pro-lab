package main

import (
	"camera-backup/archive"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type countedDisk struct {
	reads []string
	fail  string
}

func (d *countedDisk) Open(s string) (archive.File, error) {
	d.reads = append(d.reads, filepath.Base(s))
	return os.Open(s)
}
func (d *countedDisk) MkdirAll(s string, m os.FileMode) error { return os.MkdirAll(s, m) }
func (d *countedDisk) Remove(s string) error                  { return os.Remove(s) }
func (d *countedDisk) CreateExclusive(s string) (archive.Writer, error) {
	return os.OpenFile(s, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
}
func (d *countedDisk) RenameExclusive(s, n string) error {
	if filepath.Base(n) == d.fail {
		return archive.ErrPaused
	}
	if err := os.Link(s, n); err != nil {
		return err
	}
	return os.Remove(s)
}
func TestIncrementalReceipts(t *testing.T) {
	dir, root, nas := t.TempDir(), t.TempDir(), t.TempDir()
	cfg := profile{Settings: sample(), Revision: "one"}
	media := []archive.Source{{Root: root, Folder: "Internal"}}
	ctx := context.Background()
	write := func(name, content string) {
		file := filepath.Join(root, name)
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, time.Unix(100, 0), time.Unix(100, 0)); err != nil {
			t.Fatal(err)
		}
	}
	var disk countedDisk
	var count, connections int
	run := func(audit bool, want error, files int) {
		t.Helper()
		disk.reads = nil
		count, connections = 0, 0
		opt := options(cfg.Settings)
		opt.Audit = audit
		err := incremental(ctx, dir, cfg, cfg.SSID, media, opt, func(p archive.Progress) {
			if p.Count != 0 {
				count = p.Count
			}
		}, func(o archive.Options, f func(archive.Progress)) error {
			connections++
			return archive.RunSources(ctx, media, filepath.Join(nas, cfg.Path), o, &disk, f)
		})
		if !errors.Is(err, want) || files != count || files == 0 && connections != 0 {
			t.Fatalf("error %v files %d connections %d", err, count, connections)
		}
	}
	write("a.mp4", "first")
	run(false, nil, 1)
	run(false, archive.ErrEmpty, 0)
	write("b.mp4", "second")
	run(false, nil, 1)
	for _, s := range disk.reads {
		if s == "a.mp4" {
			t.Fatal("opened old video")
		}
	}
	write("b.mp4", "changed")
	run(false, nil, 1)
	cfg.Revision = "prefs"
	cfg.Photos = true
	run(false, archive.ErrEmpty, 0)
	if err := os.Remove(filepath.Join(nas, cfg.Path, "内置存储", "a.mp4")); err != nil {
		t.Fatal(err)
	}
	run(false, archive.ErrEmpty, 0)
	run(true, archive.ErrVerify, 2)
	run(false, nil, 1)
	run(true, nil, 2)
	cfg.Path = "different"
	disk.fail = "b.mp4"
	run(false, archive.ErrPaused, 2)
	disk.fail = ""
	run(false, nil, 1)
	media[0].Folder = "SD/cardA"
	run(false, nil, 2)
	media[0].Folder = "SD/cardB"
	run(false, nil, 2)
	media[0].Folder = "SD/cardA"
	run(false, archive.ErrEmpty, 0)
}
func TestReceiptMigrationAndRouting(t *testing.T) {
	dir := t.TempDir()
	cfg := profile{Settings: sample(), Revision: "old"}
	if err := save(filepath.Join(dir, "index.json"), cache{Revision: "old", Flat: true, Stamps: map[string]bool{"a": true}}); err != nil {
		t.Fatal(err)
	}
	r := loadReceipts(dir, cfg, "test")
	if !r.stamps["a"] {
		t.Fatal("missing legacy stamp")
	}
	cfg.Revision = "new"
	r = loadReceipts(dir, cfg, "test")
	if r.stamps["a"] {
		t.Fatal("reused stale revision")
	}
	cfg.MirrorHost = "192.168.1.11"
	both := receiptPath(dir, cfg.Settings, "test")
	cfg.MirrorSSID = "other"
	a, b := receiptPath(dir, cfg.Settings, "test"), receiptPath(dir, cfg.Settings, "other")
	if a == b || a == both || b == both {
		t.Fatal("destination scope collision")
	}
}

func TestEmptyPlanWaitsForCleanup(t *testing.T) {
	c := controller{cancel: func() {}, current: progress{phase: "connecting"}}
	c.update(archive.Progress{Phase: "empty", Snapshot: &archive.Summary{Files: 17}})
	if c.current.phase == "empty" || c.complete == nil {
		t.Fatal("reported done before cleanup")
	}
}

// Opt-in AC204 integration test. Only the newly generated folder is touched.
func TestLiveIncrementalSMB(t *testing.T) {
	if os.Getenv("ACTION5_INCREMENTAL_TEST") != "1" {
		t.Skip("requires configured test camera")
	}
	var cfg profile
	if load(filepath.Join(persistent, "settings.json"), &cfg) != nil || cfg.Protocol != "" || cfg.MirrorHost != "" || cfg.validate() != nil {
		t.Fatal("requires one SMB test destination")
	}
	cfg.Revision = id()
	cfg.Path = "Action5-Incremental-" + id()
	dir, root := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	media := []archive.Source{{Root: root, Folder: "Internal"}}
	defer func() {
		err := cfg.connect(context.Background(), func(dst archive.Target) error {
			for _, suffix := range []string{"/内置存储/a.mp4", "/内置存储/b.mp4", "/内置存储", ""} {
				if e := dst.Remove(cfg.Path + suffix); e != nil && !errors.Is(e, os.ErrNotExist) {
					return e
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("cleanup %s: %v", cfg.Path, err)
		}
	}()
	for i, n := range []int{1, 0, 1, 0} {
		if i%2 == 0 {
			name := filepath.Join(root, []string{"a.mp4", "b.mp4"}[i/2])
			if e := os.WriteFile(name, make([]byte, 128<<10), 0600); e != nil {
				t.Fatal(e)
			}
			when := time.Now().Add(-time.Minute)
			if e := os.Chtimes(name, when, when); e != nil {
				t.Fatal(e)
			}
		}
		connections := 0
		var last archive.Progress
		err := incremental(ctx, dir, cfg, cfg.SSID, media, archive.Options{Flat: true}, func(p archive.Progress) { last = p }, func(o archive.Options, report func(archive.Progress)) error {
			connections++
			return cfg.connect(ctx, func(dst archive.Target) error { return archive.RunSources(ctx, media, cfg.Path, o, dst, report) })
		})
		t.Logf("pass %d: connections=%d checked=%d sent=%d", i+1, connections, last.Verified, last.Sent)
		if n == 0 && !errors.Is(err, archive.ErrEmpty) || n == 1 && err != nil || connections != n || last.Verified != n || last.Sent != int64(n)<<17 {
			t.Fatal("unexpected transfer", err)
		}
	}
}

// The final scan covers the full requested scope, including receipt hits.
// There is still no reason to open an unchanged remote file.
func TestIncrementalChecksOriginalScope(t *testing.T) {
	for _, tc := range []struct {
		name     string
		selected bool
		change   string
		want     error
	}{
		{"new segment", false, "add", archive.ErrChanged},
		{"replaced receipt hit", false, "replace", archive.ErrChanged},
		{"deleted receipt hit", false, "delete", archive.ErrChanged},
		{"changed selected receipt hit", true, "replace", archive.ErrChanged},
		{"unrelated new segment while selecting", true, "add", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, root, nas := t.TempDir(), t.TempDir(), t.TempDir()
			cfg := profile{Settings: sample(), Revision: "one"}
			media := []archive.Source{{Root: root, Folder: "Internal"}}
			ctx := context.Background()
			write := func(name, value string) {
				p := filepath.Join(root, name)
				if e := os.WriteFile(p, []byte(value), 0600); e != nil {
					t.Fatal(e)
				}
				if e := os.Chtimes(p, time.Unix(100, 0), time.Unix(100, 0)); e != nil {
					t.Fatal(e)
				}
			}
			write("a.mp4", "old")
			write("b.mp4", "pending")
			opt := options(cfg.Settings)
			view, e := archive.Preview(ctx, media, opt, nil)
			if e != nil || view.Files != 2 {
				t.Fatal(view.Files, e)
			}
			old, pending := view.Entries[0].ID, view.Entries[1].ID
			if tc.selected {
				opt.Keys = []string{old, pending}
			}
			if e = save(receiptPath(dir, cfg.Settings, cfg.SSID), map[string]bool{old: true}); e != nil {
				t.Fatal(e)
			}
			disk := &countedDisk{}
			mutated, completed := false, false
			e = incremental(ctx, dir, cfg, cfg.SSID, media, opt, func(p archive.Progress) {
				if p.Snapshot != nil {
					completed = true
				}
				if mutated || p.Phase != "recheck" {
					return
				}
				mutated = true
				switch tc.change {
				case "add":
					write("c.mp4", "new")
				case "replace":
					write("a.mp4", "different")
				case "delete":
					if e := os.Remove(filepath.Join(root, "a.mp4")); e != nil {
						t.Fatal(e)
					}
				}
			}, func(o archive.Options, f func(archive.Progress)) error {
				return archive.RunSources(ctx, media, nas, o, disk, f)
			})
			if !mutated || !errors.Is(e, tc.want) || completed != (tc.want == nil) {
				t.Fatalf("mutated=%t completed=%t err=%v want=%v", mutated, completed, e, tc.want)
			}
			if !loadReceipts(dir, cfg, cfg.SSID).stamps[pending] {
				t.Fatal("lost verified work")
			}
			for _, file := range disk.reads {
				if file == "a.mp4" || file == "c.mp4" {
					t.Fatal("unexpected read", file)
				}
			}
		})
	}
}
