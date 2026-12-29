package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// The panel needs only connection state and a pending count. It never polls
// the file catalog or the backup history.
func (c *controller) hub(ctx context.Context) string {
	c.refreshWifi(ctx)
	flags := 0
	for i, v := range []bool{c.cfg.validate() == nil, auditing(c.displayTrigger()), c.cfg.After == "off", c.lanBusy || c.wifiBusy(), c.ssh.state == "on", c.wifi.mode == "sta" && c.wifi.ip != "" && c.wifi.ip != "-", c.wifi.mode == "ap"} {
		if v {
			flags |= 1 << i
		}
	}
	pending := -1
	if c.dash.Scanned {
		pending = c.dash.Pending
	}
	// The row carries the pending count, preference bits and either the
	// network needing consent or the current upload rate (never a password).
	name := "HUB"
	connected := flags&32 != 0
	blocked := connected && (c.cfg.denied(c.wifi.current.name) || flags&1 != 0 && !c.cfg.allowed(c.wifi.current.name))
	prefs := 0
	for i, on := range []bool{c.cfg.Charging, c.cfg.Photos, c.cfg.Sidecars,
		c.wifi.mode == "ap" && c.cfg.Switch && c.cfg.allowed(c.cfg.SSID), blocked, c.cfg.After == "awake", c.cfg.Protocol != "" || len(c.cfg.User) > 63 || len(c.cfg.Path) > 63 || len(c.cfg.Share) > 63, c.trigger == "configure" && c.cancel != nil, c.trigger == "configure" && c.cancel == nil} {
		if on {
			prefs |= 1 << i
		}
	}
	if blocked && validSSID(c.wifi.current.name) {
		name = c.wifi.current.name
	} else if c.current.phase == "upload" && c.dash.Rate > 0 && time.Since(c.meter.sampled) < 3*time.Second {
		name = fmt.Sprintf("%.1f MB/s", float64(c.dash.Rate)/1e6)
	}
	return fmt.Sprintf("W1 hub - idle\n%x %d %d %d\n.\n", name, pending, prefs, flags)
}

// Preferences never change a destination, a network permission or a secret.
func (c *controller) preference(ctx context.Context, args []string) string {
	state := "busy"
	if len(args) != 3 || ctx.Err() != nil || c.cfg.validate() != nil {
		state = "invalid"
	} else if !c.wifiBusy() && c.cancel == nil && !c.lanBusy && c.pair == nil && !c.pausedJob() && c.powerAt.IsZero() && c.retryAt.IsZero() {
		next := c.cfg.clone()
		state = "idle"
		switch args[2] {
		case "charge1", "charge0":
			next.Charging = args[2] == "charge1"
		case "photos1", "photos0":
			next.Photos = args[2] == "photos1"
		case "sidecars1", "sidecars0":
			next.Sidecars = args[2] == "sidecars1"
		case "poweroff":
			next.After = "off"
		case "idle":
			next.After = "idle"
		case "awake":
			next.After = "awake"
		default:
			state = "invalid"
		}
		if state == "idle" && next.Settings != c.cfg.Settings {
			if save(filepath.Join(c.dir, "settings.json"), next) != nil {
				state = "failed"
			} else {
				if next.Photos != c.cfg.Photos || next.Sidecars != c.cfg.Sidecars {
					c.dash.Scanned = false
					c.catalog = nil
				}
				c.cfg = next
				c.settingsKey = id()
			}
		}
	}
	return strings.Replace(c.hub(ctx), "hub - idle", "hub - "+state, 1)
}
