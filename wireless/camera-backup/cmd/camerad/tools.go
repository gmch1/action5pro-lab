package main

import (
	"context"
	"encoding/hex"
	"fmt"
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
	case "pref":
		return c.preference(ctx, args)
	case "home":
		return c.hub(ctx)
	}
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
		if c.cfg.denied(s.SSID) {
			state = "denied"
		} else if e != nil {
			state = "invalid"
		} else if !c.begin(ctx, "configure", 0, &merged) {
			state = "busy"
		} else {
			state = "accepted"
		}
	case "status":
	default:
		state = "invalid"
	}
	c.refreshWifi(ctx)
	if c.cfg.Protocol != "" || len(c.cfg.Path) > 63 || len(c.cfg.User) > 63 || len(c.cfg.Share) > 63 {
		state = "web"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "W1 nas - %s\n", state)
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
	b.WriteString(".\n")
	return b.String()
}
