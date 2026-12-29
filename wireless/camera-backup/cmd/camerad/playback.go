package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A mark belongs to a single open media path, never a guessed gallery index.
// Thumbnails, multi-file prefetch and unknown playback paths get no mark.
func (c *controller) playback() string {
	if c.cancel != nil || !c.dash.Scanned {
		return "0\n.\n"
	}
	procs, _ := filepath.Glob("/proc/[0-9]*/exe")
	var file string
	for _, p := range procs {
		exe, _ := os.Readlink(p)
		if exe != "/usr/bin/dji_media_server" {
			continue
		}
		fds, _ := filepath.Glob(filepath.Dir(p) + "/fd/*")
		for _, fd := range fds {
			n, e := os.Readlink(fd)
			if e != nil || !strings.HasPrefix(n, "/mnt/media_rw/") || !strings.Contains(n, "/DCIM/") {
				continue
			}
			switch strings.ToLower(filepath.Ext(n)) {
			case ".mp4", ".mov", ".osv", ".jpg", ".jpeg":
			default:
				continue
			}
			if file != "" && file != n {
				return "0\n.\n"
			}
			file = n
		}
	}
	if file != "" {
		for _, r := range c.catalog {
			if r.Source != file {
				continue
			}
			st, e := os.Lstat(file)
			if e != nil || !st.Mode().IsRegular() || st.Size() != r.Size || st.ModTime().Unix() != r.Modified || time.Since(st.ModTime()) < 30*time.Second {
				break
			}
			if r.State == "verified" {
				return "1\n.\n"
			}
			return "2\n.\n"
		}
	}
	return "0\n.\n"
}
