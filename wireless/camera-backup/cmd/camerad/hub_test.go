package main

import (
	"camera-backup/archive"
	"context"
	"testing"
)

func TestGroupKeepsVolumesAndFilesSeparate(t *testing.T) {
	files := []archive.Entry{
		{ID: "a", Name: "Internal/001.LRF", State: "verified", Size: 3},
		{ID: "b", Name: "Internal/001.MP4", State: "verified", Size: 20},
		{ID: "c", Name: "Internal/001.WAV", State: "missing", Size: 2},
		{ID: "d", Name: "SD/card/001.MP4", State: "verified", Size: 100},
		{ID: "e", Name: "Internal/001.JPG", State: "verified", Size: 4},
	}
	groups := groupMedia(files)
	if len(groups) != 3 || len(groups[0].Keys) != 3 || groups[0].State != 2 || groups[0].Size != 25 || groups[0].Name != "001.MP4" || groups[1].State != 1 {
		t.Fatal(groups)
	}
	files[0].ID = "replacement"
	if groups[0].ID == groupMedia(files)[0].ID {
		t.Fatal("stale confirmation")
	}
}
func TestOnlyAutoIsAToggle(t *testing.T) {
	c := controller{dir: t.TempDir(), cfg: profile{Settings: sample(), Revision: "current"}}
	if c.changeAuto("sd-off") != "invalid" || c.changeAuto("auto-on") != "saved" || !c.cfg.Charging {
		t.Fatal("toggle")
	}
	if c.changeAuto("auto-off") != "saved" || c.cfg.Charging {
		t.Fatal("disable")
	}
	_, stop := context.WithCancel(context.Background())
	defer stop()
	c.cancel = stop
	if c.changeAuto("auto-on") != "busy" {
		t.Fatal("changed during backup")
	}
}
