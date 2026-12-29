package archive

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlatLayout(t *testing.T) {
	dst, internal, card := t.TempDir(), t.TempDir(), t.TempDir()
	for _, dir := range []string{"100MEDIA", "101MEDIA"} {
		must := func(e error) {
			if e != nil {
				t.Fatal(e)
			}
		}
		must(os.Mkdir(filepath.Join(card, dir), 0700))
		write(t, filepath.Join(card, dir, "clip.MP4"), dir)
	}
	write(t, filepath.Join(internal, "clip.MP4"), "internal")
	src := []Source{{Root: internal, Folder: "Internal"}, {Root: card, Folder: "SD/card-test"}}
	target := &disk{}
	var result Progress
	run := func(audit bool) {
		e := RunSources(context.Background(), src, dst, Options{Flat: true, Audit: audit}, target, func(p Progress) { result = p })
		if e != nil || result.Verified != 3 {
			t.Fatal(e, result)
		}
	}
	run(false)
	if target.opens != 3 {
		t.Fatal("lost file")
	}
	run(false)
	run(true)
	if target.opens != 3 {
		t.Fatal("duplicate upload")
	}
	for _, dir := range []string{"内置存储", "SD卡"} {
		entries, e := os.ReadDir(filepath.Join(dst, dir))
		if e != nil || len(entries) == 0 {
			t.Fatal(dir, e)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasPrefix(entry.Name(), "clip") {
				t.Fatal(entry.Name())
			}
		}
	}
	entries, _ := os.ReadDir(dst)
	if len(entries) != 2 {
		t.Fatal(entries)
	}
}
