package archive

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDashcamKeepsSixHoursOfSegments(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	const count = 360
	var names []string
	for i := 0; i < count; i++ {
		// Simulate a filename counter wrapping in the middle of a trip.
		n := fmt.Sprintf("DJI_%04d.MP4", (i+9900)%10000)
		names = append(names, n)
		p := filepath.Join(src, n)
		write(t, p, fmt.Sprintf("segment-%d", i))
		ts := time.Unix(100+60*int64(i), 0)
		if e := os.Chtimes(p, ts, ts); e != nil {
			t.Fatal(e)
		}
	}
	ctx := context.Background()
	d := &disk{}
	sources := []Source{{Root: src}}
	opt := Options{Dashcam: true}
	var final Progress
	e := RunSources(ctx, sources, dst, opt, d, func(p Progress) {
		if p.Phase == "scan" && p.Name != names[p.Index-1] {
			t.Fatalf("wrong segment %d: %s", p.Index, p.Name)
		}
		final = p
	})
	if e != nil || final.Verified != count || d.opens != count {
		t.Fatal(e, final.Verified, d.opens)
	}
	for i, n := range names {
		b, e := os.ReadFile(filepath.Join(dst, n))
		if e != nil || string(b) != fmt.Sprintf("segment-%d", i) {
			t.Fatal(n, e)
		}
	}
	// Reused names do not silently replace a previously uploaded minute.
	write(t, filepath.Join(src, names[0]), "new recording")
	opt.KeepBoth = true
	e = RunSources(ctx, sources, dst, opt, d, func(p Progress) { final = p })
	if e != nil || final.Uploaded != 1 || final.Existing != 359 {
		t.Fatal(e, final)
	}
	b, e := os.ReadFile(filepath.Join(dst, names[0]))
	if e != nil || string(b) != "segment-0" {
		t.Fatal("old recording replaced")
	}
}

func TestDashcamTailIsGuarded(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "z.mp4"), "closed")
	tail := filepath.Join(src, "a.mp4")
	if e := os.WriteFile(tail, []byte("recent"), 0600); e != nil {
		t.Fatal(e)
	}
	sources := []Source{{Root: src}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &disk{}
	e := RunSources(ctx, sources, dst, Options{Dashcam: true}, d, func(p Progress) {
		if p.Phase == "scan" && p.Name == "a.mp4" {
			cancel()
		}
	})
	if !errors.Is(e, context.Canceled) || d.opens != 1 {
		t.Fatal(e, d.opens)
	}
	if _, e = os.Stat(filepath.Join(dst, "a.mp4")); !os.IsNotExist(e) {
		t.Fatal("premature tail")
	}
	ctx = context.Background()
	if e = RunSources(ctx, sources, dst, Options{Dashcam: true, Audit: true}, d, func(Progress) {}); !errors.Is(e, ErrChanged) {
		t.Fatal("audit must stay strict", e)
	}
	when := time.Now().Add(-stableAge + 150*time.Millisecond)
	if e = os.Chtimes(tail, when, when); e != nil {
		t.Fatal(e)
	}
	e = RunSources(ctx, sources, dst, Options{Dashcam: true}, d, func(p Progress) {
		if p.Phase == "upload" && time.Since(when) < stableAge {
			t.Error("started before settling")
		}
	})
	if e != nil || d.opens != 2 {
		t.Fatal(e, d.opens)
	}
}
