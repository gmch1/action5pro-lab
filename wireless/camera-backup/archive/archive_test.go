package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type disk struct {
	beforeCommit func(string)
	opens        int
	corrupt      bool
}

func (d *disk) Open(s string) (File, error) {
	if d.corrupt && strings.HasSuffix(s, ".partial") {
		if err := os.WriteFile(s, []byte("xxxx"), 0600); err != nil {
			return nil, err
		}
	}
	return os.Open(s)
}
func (d *disk) CreateExclusive(s string) (Writer, error) {
	d.opens++
	return os.OpenFile(s, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}
func (d *disk) MkdirAll(s string, m os.FileMode) error { return os.MkdirAll(s, m) }
func (d *disk) RenameExclusive(s, n string) error {
	if d.beforeCommit != nil {
		d.beforeCommit(n)
	}
	if err := os.Link(s, n); err != nil {
		return err
	}
	return os.Remove(s)
}
func (d *disk) Remove(s string) error { return os.Remove(s) }
func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	when := time.Unix(100, 0)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}
func TestRun(t *testing.T) {
	for _, kind := range []string{"normal", "dest_deleted", "newtarget", "conflict", "same_size", "race", "corrupt", "changed", "newfile", "cancel", "missing", "empty", "recent", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			src, dst := t.TempDir(), t.TempDir()
			file := filepath.Join(src, "clip.MP4")
			out := filepath.Join(dst, "clip.MP4")
			d := &disk{}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if kind != "empty" && kind != "missing" {
				write(t, file, "abcd")
			}
			run := func() error {
				return Run(ctx, src, dst, d, func(p Progress) {
					if p.Phase == "upload" {
						switch kind {
						case "cancel":
							cancel()
						case "changed":
							write(t, file, "efgh")
						case "newfile":
							write(t, filepath.Join(src, "new.mov"), "abcd")
						}
					}
				})
			}
			var want error
			switch kind {
			case "dest_deleted", "newtarget", "normal":
				if e := run(); e != nil {
					t.Fatal(e)
				}
				if kind == "dest_deleted" {
					if e := os.Remove(out); e != nil {
						t.Fatal(e)
					}
				} else if kind == "newtarget" {
					dst = t.TempDir()
					out = filepath.Join(dst, "clip.MP4")
				}
			case "conflict":
				write(t, out, "earlier")
				want = ErrConflict
			case "same_size":
				write(t, out, "old!")
				want = ErrConflict
			case "race":
				d.beforeCommit = func(s string) { write(t, s, "old!") }
				want = os.ErrExist
			case "corrupt":
				d.corrupt = true
				want = ErrVerify
			case "changed", "newfile":
				want = ErrChanged
			case "cancel":
				want = context.Canceled
			case "missing":
				src = filepath.Join(src, "absent")
				want = os.ErrNotExist
			case "empty":
				want = ErrEmpty
			case "recent":
				if e := os.Chtimes(file, time.Now(), time.Now()); e != nil {
					t.Fatal(e)
				}
				want = ErrChanged
			case "symlink":
				if e := os.Symlink(file, filepath.Join(src, "link.mp4")); e != nil {
					t.Fatal(e)
				}
				want = ErrChanged
			}
			if err := run(); !errors.Is(err, want) || (kind == "cancel" && err != context.Canceled) {
				t.Fatalf("got %v want %v", err, want)
			}
			if kind == "normal" && d.opens != 1 {
				t.Fatal("duplicate write")
			}
			data, e := os.ReadFile(out)
			switch kind {
			case "race", "same_size":
				if string(data) != "old!" {
					t.Fatal("overwrote old file")
				}
			case "conflict":
				if string(data) != "earlier" {
					t.Fatal("overwrote old file")
				}
			case "dest_deleted", "newtarget", "normal", "newfile":
				if string(data) != "abcd" {
					t.Fatal("bad archive")
				}
			default:
				if !errors.Is(e, os.ErrNotExist) {
					t.Fatal("unexpected commit")
				}
			}
			if leftovers, _ := filepath.Glob(filepath.Join(dst, "*.partial")); len(leftovers) > 0 {
				t.Fatal("partial left behind")
			}
		})
	}
}

func TestMultipleSources(t *testing.T) {
	internal, card, dst := t.TempDir(), t.TempDir(), t.TempDir()
	id := "a"
	sources := []Source{{Root: internal, Folder: "Internal"}, {Root: card, Folder: "SD/01", Identity: func() (string, error) { return id, nil }}}
	for _, f := range []string{"a.mp4", "RAW.DNG", "a.jpeg", "相片.JPG", "a.WAV", "a.LRF", "unrelated.txt"} {
		write(t, filepath.Join(card, f), "card")
	}
	write(t, filepath.Join(internal, "a.mp4"), "internal")
	d := &disk{}
	run := func(o Options) error { return RunSources(context.Background(), sources, dst, o, d, func(Progress) {}) }
	if err := run(Options{}); err != nil || d.opens != 2 {
		t.Fatal(err, d.opens)
	}
	all := Options{Photos: true, Sidecars: true, KeepBoth: true}
	if err := run(all); err != nil || d.opens != 7 {
		t.Fatal(err, d.opens)
	}
	write(t, filepath.Join(card, "a.mp4"), "new!")
	for i := 0; i < 2; i++ {
		if err := run(all); err != nil || d.opens != 8 {
			t.Fatal(err, d.opens)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "SD/01/a.mp4")); string(b) != "card" {
		t.Fatal("lost original")
	}
	write(t, filepath.Join(card, "added.mp4"), "more")
	d.beforeCommit = func(string) { id = "b" }
	if !errors.Is(run(all), ErrChanged) {
		t.Fatal("card change ignored")
	}
	sources[1].Identity = func() (string, error) { return "", os.ErrNotExist }
	if !errors.Is(run(all), ErrChanged) {
		t.Fatal("missing card ignored")
	}
}

type limited struct{ *disk }

func (limited) Space(string) (uint64, bool) { return 1, true }
func TestQuota(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "clip.MOV"), "abcd")
	remote := limited{&disk{}}
	run := func() error { return Run(context.Background(), src, dst, remote, func(Progress) {}) }
	if !errors.Is(run(), ErrSpace) || remote.opens != 0 {
		t.Fatal("wrote to a full volume")
	}
	write(t, filepath.Join(dst, "clip.MOV"), "abcd")
	if e := run(); e != nil {
		t.Fatal("matching remote needs no space", e)
	}
}

type resumableDisk struct {
	*disk
	owned  string
	prefix int64
}

func (r *resumableDisk) Prepare(_ string, _ [32]byte) (string, error) { return r.owned, nil }
func (r *resumableDisk) CreateExclusive(path string) (Writer, error) {
	r.owned = path
	return r.disk.CreateExclusive(path)
}
func (r *resumableDisk) Append(path string, n int64) (Writer, error) {
	r.prefix = n
	f, e := os.OpenFile(path, os.O_WRONLY, 0)
	if e != nil {
		return nil, e
	}
	_, e = f.Seek(n, 0)
	return f, e
}
func TestResume(t *testing.T) {
	for _, kind := range []string{"pause", "corrupt", "cancel", "disconnect"} {
		t.Run(kind, func(t *testing.T) {
			src, dst := t.TempDir(), t.TempDir()
			r := &resumableDisk{disk: &disk{}}
			data := strings.Repeat("0123456789", 100000)
			write(t, filepath.Join(src, "f.mp4"), data)
			ctx, cancel := context.WithCancelCause(context.Background())
			e := Run(ctx, src, dst, r, func(p Progress) {
				if p.Phase == "upload" {
					switch kind {
					case "cancel":
						cancel(ErrDiscard)
					case "disconnect":
						cancel(context.DeadlineExceeded)
					default:
						cancel(ErrPaused)
					}
				}
			})
			if !errors.Is(e, context.Canceled) {
				t.Fatal(e)
			}
			if kind == "cancel" {
				if _, e := os.Stat(r.owned); !os.IsNotExist(e) {
					t.Fatal("not removed")
				}
				return
			}
			st, e := os.Stat(r.owned)
			if e != nil || st.Size() != 256<<10 {
				t.Fatal(st, e)
			}
			if kind == "corrupt" {
				write(t, r.owned, "wrong")
			}
			var last Progress
			e = Run(context.Background(), src, dst, r, func(p Progress) { last = p })
			if e != nil {
				t.Fatal(e)
			}
			if kind == "corrupt" && r.prefix != 0 || kind != "corrupt" && r.prefix != 256<<10 {
				t.Fatal(r.prefix)
			}
			if last.Offset != r.prefix || last.Sent+r.prefix != int64(len(data)) || last.Verified != 1 {
				t.Fatal(last)
			}
			b, e := os.ReadFile(filepath.Join(dst, "f.mp4"))
			if e != nil || string(b) != data {
				t.Fatal("bad output")
			}
		})
	}
}

func TestPendingEstimates(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "A.MOV"), "12345")
	src := []Source{{Root: root, Folder: "Internal"}}
	first, e := Preview(context.Background(), src, Options{}, nil)
	if e != nil || first.Pending != 1 || first.PendingBytes != 5 {
		t.Fatal(e, first)
	}
	write(t, filepath.Join(root, "B.MOV"), "123")
	second, e := Preview(context.Background(), src, Options{}, first.Stamps)
	if e != nil || second.Pending != 1 || second.PendingBytes != 3 || second.Size != 8 {
		t.Fatal(e, second)
	}
}

func TestDateFoldersAndWindow(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	for i, name := range []string{"new.mp4", "old.mp4"} {
		p := filepath.Join(root, name)
		stamp := now.Add(-time.Hour * time.Duration(1+48*i))
		if os.WriteFile(p, []byte("test"), 0600) != nil || os.Chtimes(p, stamp, stamp) != nil {
			t.Fatal(name)
		}
	}
	for k, format := range map[string]string{"day": "2006-01-02", "month": "2006-01"} {
		p, e := inventory(context.Background(), root, Options{Since: now.Add(-24 * time.Hour), DateFolder: k})
		if e != nil || len(p.files) != 1 || p.files[0].rel != now.Add(-time.Hour).Format(format)+"/new.mp4" {
			t.Fatal(p, e)
		}
	}
}

func TestSelectiveAndReadOnlyAudit(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	for _, n := range []string{"a.mp4", "b.mp4", "c.mp4"} {
		write(t, filepath.Join(src, n), "abcd")
	}
	ctx := context.Background()
	sources := []Source{{Root: src}}
	info, e := Preview(ctx, sources, Options{}, nil)
	if e != nil {
		t.Fatal(e)
	}
	var snap *Summary
	d := &disk{}
	run := func(o Options) error {
		return RunSources(ctx, sources, dst, o, d, func(p Progress) { snap = p.Snapshot })
	}
	if e = run(Options{Keys: []string{info.Entries[0].ID}}); e != nil || d.opens != 1 {
		t.Fatal(e)
	}
	write(t, filepath.Join(dst, "b.mp4"), "bad")
	if !errors.Is(run(Options{Audit: true}), ErrVerify) || snap == nil || snap.Pending != 2 || snap.Entries[1].State != "mismatch" || snap.Entries[2].State != "missing" || d.opens != 1 {
		t.Fatal(snap)
	}
	if !errors.Is(run(Options{Keys: []string{"stale"}}), ErrChanged) {
		t.Fatal("stale selection widened")
	}
}
