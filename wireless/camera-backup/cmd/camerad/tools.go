package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Rear-screen protocol shares the Wi-Fi worker framing. Never echo a key.
func (c *controller) toolsCommand(ctx context.Context, line string) string {
	args := strings.Fields(line)
	if len(args) < 2 || c.lab {
		return "W1 nas - invalid\n.\n"
	}
	switch args[1] {
	case "home", "auto-on", "auto-off":
		return c.hub(ctx, args[1])
	}
	if c.groups == nil {
		c.groups = groupMedia(c.catalog)
	}
	groups := c.groups
	state := "idle"
	switch args[1] {
	case "setup":
		if c.cfg.Protocol != "" || len(c.cfg.Path) > 63 || len(c.cfg.User) > 63 || len(c.cfg.Share) > 63 || len(args) != 7 || c.pair != nil || c.pausedJob() {
			state = "invalid"
			break
		}
		var v [5]string
		for i, k := range args[2:] {
			if k == "-" {
				continue
			}
			b, e := hex.DecodeString(k)
			if e != nil || !utf8.Valid(b) || len(b) > 63 {
				state = "invalid"
				break
			}
			v[i] = string(b)
		}
		if state == "invalid" {
			break
		}
		s := c.cfg.Settings
		s.Host, s.Share, s.Path, s.User, s.Password = v[0], v[1], v[2], v[3], v[4]
		if s.SSID == "" {
			s.SSID = c.wifi.current.name
		}
		merged, e := merge(c.cfg.Settings, s)
		if e != nil {
			state = "invalid"
		} else if !c.begin(ctx, "configure", 0, &merged) {
			state = "busy"
		} else {
			state = "accepted"
		}
	case "speed", "discover":
		if _, ok := c.perform(ctx, request{Action: args[1]}); !ok {
			state = "busy"
		}
	case "one":
		if len(args) != 3 {
			state = "invalid"
			break
		}
		var keys []string
		for _, g := range groups {
			if g.ID == args[2] {
				keys = g.Keys
				break
			}
		}
		if _, ok := c.perform(ctx, request{Action: "selected", Keys: keys}); !ok {
			state = "busy"
		} else {
			state = "accepted"
		}
	case "status":
	default:
		state = "invalid"
	}
	c.refreshWifi(ctx)
	if state == "idle" && c.report.Message != "" {
		state = c.report.Message
	}
	if strings.ContainsAny(state, " \t\n") || len(state) > 22 {
		state = "idle"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "W1 nas %d %s\n", len(groups), state)
	row := func(s string, x, y, z int) {
		if s == "" {
			s = "-"
		}
		for len(s) > 63 {
			_, n := utf8.DecodeLastRuneInString(s)
			s = s[:len(s)-n]
		}
		fmt.Fprintf(&b, "%x %d %d %d\n", s, x, y, z)
	}
	for _, s := range []string{c.cfg.Host, c.cfg.Share, c.cfg.Path, c.cfg.User} {
		row(s, 0, 0, 0)
	}
	row(c.wifi.current.name, int(10*c.report.Mbps), 0, 0)
	page := 0
	if len(args) == 3 && args[1] == "status" {
		page, _ = strconv.Atoi(args[2])
		page = max(0, min(page, (len(groups)-1)/3))
	}
	for i := page * 3; i < min(page*3+3, len(groups)); i++ {
		r := groups[i]
		row(filepath.Base(r.Name), int(r.Size/1000000), page, r.State)
		row(r.ID, len(r.Keys), 0, 0)
	}
	if c.report.Message == "discover" {
		for _, v := range c.report.Names[:min(len(c.report.Names), 8)] {
			row(v, 0, 0, 10)
		}
	}
	b.WriteString(".\n")
	return b.String()
}
