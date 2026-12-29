package main

import (
	"camera-backup/archive"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSimplePanel(t *testing.T) {
	c := controller{cfg: profile{Settings: sample()}, wifi: wireless{last: time.Now()}, dash: dashboard{Scanned: true, Pending: 12}}
	ctx := context.Background()
	if got := c.handle(ctx, "tools home"); !strings.HasPrefix(got, "W1 hub - idle\n485542 12 0 1\n") {
		t.Fatal(got)
	}
	if got := c.handle(ctx, "tools status"); strings.Contains(got, "test-password") || strings.Contains(got, "746573742d70617373776f7264") {
		t.Fatal("password returned")
	}
	for _, op := range []string{"one stale", "auto-on", "sd-on"} {
		if !strings.Contains(c.handle(ctx, "tools "+op), "invalid") {
			t.Fatal(op)
		}
	}
}

func TestGuideAndPreferences(t *testing.T) {
	ctx := context.Background()
	c := controller{dir: t.TempDir(), wifi: wireless{last: time.Now(), mode: "sta", ip: "192.168.1.3", current: accessPoint{name: "test"}}}
	c.cfg.Networks = []savedNetwork{{SSID: "test", Trusted: false}}
	if got := c.handle(ctx, "tools home"); !strings.Contains(got, "74657374 -1 16 32") {
		t.Fatal(got)
	}
	if got := c.handle(ctx, "tools pref charge1"); !strings.Contains(got, "invalid") {
		t.Fatal(got)
	}
	c.cfg.Settings = sample()
	c.cfg.Networks[0].Trusted = true
	for _, v := range []string{"charge1", "photos1", "sidecars1", "poweroff"} {
		if got := c.handle(ctx, "tools pref "+v); !strings.Contains(got, "hub - idle") {
			t.Fatal(got)
		}
	}
	if !c.cfg.Charging || !c.cfg.Photos || !c.cfg.Sidecars || c.cfg.After != "off" || c.cfg.Password != sample().Password {
		t.Fatal("preference update")
	}
	c.lanBusy = true
	if got := c.handle(ctx, "tools pref charge0"); !strings.Contains(got, "busy") || !c.cfg.Charging {
		t.Fatal(got)
	}
	c.lanBusy = false
	c.wifi.mode = "ap"
	if got := c.handle(ctx, "tools home"); !strings.Contains(got, "485542 -1 15 69") {
		t.Fatal(got)
	}
}

func TestCameraSetupProbe(t *testing.T) {
	for _, failure := range []error{nil, errNetwork} {
		ctx := context.Background()
		c := controller{dir: t.TempDir(), wifi: wireless{last: time.Now(), mode: "sta", ip: "192.168.1.3", current: accessPoint{name: "test"}}}
		done := make(chan struct{})
		c.work = func(context.Context, func(archive.Progress)) error { <-done; return failure }
		s := sample()
		request := fmt.Sprintf("tools setup %x %x %x %x %x", s.Host, s.Share, s.Path, s.User, s.Password)
		got := c.handle(ctx, request)
		during := c.handle(ctx, "tools home")
		close(done)
		c.wg.Wait()
		if !strings.Contains(got, "accepted") || !strings.Contains(during, " -1 128 32") {
			t.Fatal(got, during)
		}
		if (c.cfg.Host == s.Host) != (failure == nil) {
			t.Fatal("unexpected commit")
		}
		if (c.current.phase == "configured") != (failure == nil) {
			t.Fatal(c.current.phase)
		}
		if !strings.Contains(c.handle(ctx, "tools home"), " -1 256 ") {
			t.Fatal("missing setup result")
		}
	}
}
