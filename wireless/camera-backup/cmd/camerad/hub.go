package main

import (
	"camera-backup/archive"
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// A group never crosses a volume or a directory. Its ID includes every
// member, so a stale confirmation can't select a replacement clip.
type clipGroup struct {
	Name, ID string
	State    int
	Size     int64
	Keys     []string
}

func groupMedia(files []archive.Entry) []clipGroup {
	groups := make([]clipGroup, 0)
	slots := map[string]int{}
	for _, f := range files {
		ext := filepath.Ext(f.Name)
		key := strings.TrimSuffix(f.Name, ext)
		switch strings.ToLower(ext) {
		case ".mp4", ".mov", ".osv", ".lrf", ".wav":
		default:
			key = f.Name
		}
		i, ok := slots[key]
		if !ok {
			i = len(groups)
			slots[key] = i
			groups = append(groups, clipGroup{Name: filepath.Base(f.Name), State: 1})
		}
		g := &groups[i]
		switch strings.ToLower(ext) {
		case ".mp4", ".mov", ".osv":
			g.Name = filepath.Base(f.Name)
		}
		g.Size += f.Size
		g.Keys = append(g.Keys, f.ID)
		switch f.State {
		case "verified":
		case "mismatch":
			g.State = 3
		case "missing":
			if g.State != 3 {
				g.State = 2
			}
		default:
			if g.State == 1 {
				g.State = 0
			}
		}
	}
	for i := range groups {
		g := &groups[i]
		h := sha256.Sum256([]byte(strings.Join(g.Keys, "/")))
		g.ID = fmt.Sprintf("%x", h[:16])
	}
	return groups
}

func (c *controller) hub(ctx context.Context, op string) string {
	c.refreshWifi(ctx)
	mounts, err := storageMounts(read("/proc/self/mountinfo"))
	state := "idle"
	if op != "home" {
		state = c.changeAuto(op)
	}
	flags := 0
	for i, v := range []bool{c.cfg.validate() == nil, c.cfg.Charging, err != nil, len(mounts) > 1, c.ssh.state == "on", c.wifi.mode == "sta" && c.wifi.ip != "-", c.wifi.mode == "ap"} {
		if v {
			flags |= 1 << i
		}
	}
	pending := -1
	if c.dash.Scanned {
		pending = c.dash.Pending
	}
	ip := c.wifi.ip
	if ip == "" {
		ip = "-"
	}
	mins := max(0, int((time.Until(c.ssh.until)+time.Minute-1)/time.Minute))
	return fmt.Sprintf("W1 hub %s %s\n485542 %d %d %d\n.\n", ip, state, pending, mins, flags)
}
func (c *controller) changeAuto(op string) string {
	if c.lab || c.lanBusy || c.cancel != nil || c.pair != nil || c.pausedJob() || c.wifiBusy() || !c.powerAt.IsZero() {
		return "busy"
	}
	if c.cfg.validate() != nil {
		return "nosetup"
	}
	next := c.cfg
	switch op {
	case "auto-on", "auto-off":
		next.Charging = op == "auto-on"
	default:
		return "invalid"
	}
	if save(filepath.Join(c.dir, "settings.json"), next) != nil {
		return "saveerror"
	}

	c.cfg = next
	c.settingsKey = id()
	c.controlKey = id()
	c.ticket = ticket{}
	return "saved"
}
