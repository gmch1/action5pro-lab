package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testService(t *testing.T) *controller {
	t.Helper()
	return &controller{dir: t.TempDir(), maintenanceState: maintenanceState{service: true, release: "release-test"},
		cfg: profile{Settings: sample()}, current: progress{phase: "idle"}}
}

func hold(t *testing.T, c *controller, ttl time.Duration, expected string) (net.Conn, chan struct{}) {
	t.Helper()
	server, client := net.Pipe()
	t.Cleanup(func() { client.Close() })
	done := make(chan struct{})
	go func() { c.lease(context.Background(), server, ttl); close(done) }()
	client.SetDeadline(time.Now().Add(2 * time.Second))
	if v, e := bufio.NewReader(client).ReadString('\n'); e != nil || v != expected+"\n" {
		t.Fatalf("%q %v", v, e)
	}
	return client, done
}
func TestMaintenanceBlocksJobs(t *testing.T) {
	c := testService(t)
	ctx := context.Background()
	conn, done := hold(t, c, 2*time.Second, "ready")
	hold(t, c, 2*time.Second, "busy")
	for _, cmd := range []string{"wifi ap", "start", "shutdown", "pair", "ssh on", "tools pref charge1"} {
		if c.handle(ctx, cmd) != "busy\n" {
			t.Fatal(cmd)
		}
	}
	if c.begin(ctx, "charge", 0, nil) {
		t.Fatal("scheduled while leased")
	}
	if c.handle(ctx, "status") != "v1 idle 0 0 0 false\n" {
		t.Fatal("read-only status")
	}
	conn.Write([]byte("renew\n"))
	if line, _ := bufio.NewReader(conn).ReadString('\n'); line != "ready\n" {
		t.Fatal("renew")
	}
	conn.Close()
	<-done
	if c.inhibited() {
		t.Fatal("leaked lease")
	}
	if _, ok := c.perform(ctx, request{Action: "maintain"}); ok {
		t.Fatal("web maintenance")
	}
}

func TestMaintenanceTimeoutAndBusy(t *testing.T) {
	c := testService(t)
	_, done := hold(t, c, 40*time.Millisecond, "ready")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("lease stuck")
	}
	if c.inhibited() {
		t.Fatal("expired lease")
	}
	c.pair = &pairSession{}
	hold(t, c, time.Second, "busy")
	c.pair = nil
	c.lanBusy = true
	hold(t, c, time.Second, "busy")
	c.lanBusy = false
	c.powerAt = time.Now()
	hold(t, c, time.Second, "busy")
	c.powerAt = time.Time{}
	c.probing = true
	hold(t, c, time.Second, "busy")
}

func TestProbeAndLiveVersion(t *testing.T) {
	c := testService(t)
	ctx := context.Background()
	if err := os.Symlink("other-version", filepath.Join(c.dir, "current")); err != nil {
		t.Fatal(err)
	}
	if c.live(ctx).Version != "release-test" {
		t.Fatal("reported link instead of process")
	}
	path := filepath.Join(c.dir, "transaction.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if c.handle(ctx, "pair") != "busy\n" {
		t.Fatal("pending transaction")
	}
	c.probing = true
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if c.handle(ctx, "wifi scan") != "busy\n" {
		t.Fatal("probe not finished")
	}
	var info map[string]any
	s := c.handle(ctx, "health")
	if json.Unmarshal([]byte(s), &info) != nil || info["pending"] != true ||
		info["release"] != "release-test" || strings.Contains(s, c.cfg.Password) || strings.Contains(s, c.cfg.Host) {
		t.Fatal("bad health response")
	}
}

func TestNoPlugOrBootEventOnUpgrade(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "transaction.json"), []byte(`{"boot_id":"same","action":"install","before":"release-a"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if !inPlaceUpdate(dir, "same") || inPlaceUpdate(dir, "new") {
		t.Fatal("boot classification")
	}
	cycle := chargeCycle{suppressed: inPlaceUpdate(dir, "same")}
	now := time.Now()
	if cycle.tick(now, true, true, false, "idle") || cycle.tick(now.Add(time.Minute), true, true, false, "idle") {
		t.Fatal("spurious plug cycle")
	}
	cycle.tick(now, false, true, false, "idle")
	cycle.tick(now, true, true, false, "idle")
	if !cycle.tick(now.Add(time.Minute), true, true, false, "idle") {
		t.Fatal("real plug event lost")
	}
}
