package main

import (
	"camera-backup/archive"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRemote struct {
	archive.Target
	removed string
}

func (t *fakeRemote) Remove(s string) error { t.removed = s; return nil }
func TestRecoverOwnedPartial(t *testing.T) {
	p := "dir/.ac204-" + strings.Repeat("e", 32) + ".partial"
	for _, v := range []partial{{"1", p, "", ""}, {"2", p, "", ""}, {"1", "dir/clip.mp4", "", ""}, {"1", "dir/../" + p, "", ""}, {"1", "dir/..\\" + p, "", ""}} {
		f := &fakeRemote{}
		journal := filepath.Join(t.TempDir(), "pending.json")
		if save(journal, v) != nil {
			t.Fatal("write")
		}
		tr := tracked{Target: f, journal: journal, revision: "1", prefix: "dir"}
		e := tr.recover()
		if v.Revision == "1" && v.Name == p {
			if f.removed != p || e != nil {
				t.Fatal(e)
			}
			if _, err := os.Stat(journal); !os.IsNotExist(err) {
				t.Fatal("stale record")
			}
		} else if !errors.Is(e, errJournal) || f.removed != "" {
			t.Fatal("unsafe recovery", v)
		}
	}
}
