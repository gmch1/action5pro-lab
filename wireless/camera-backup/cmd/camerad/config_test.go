package main

import (
	"bytes"
	"camera-backup/archive"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sample() Settings {
	return Settings{Host: "192.168.1.10", Share: "media", User: "demo", Password: "test-password", WiFiKey: "test-wifikey", SSID: "test", Path: "dir/one", Switch: true}
}
func TestSettings(t *testing.T) {
	old := sample()
	if old.validate() != nil {
		t.Fatal("rejected")
	}
	if s, e := merge(old, old.redacted()); s != old || e != nil {
		t.Fatal("reuse")
	}
	for _, change := range []func(*Settings){func(s *Settings) { s.Host = "8.8.8.8" }, func(s *Settings) { s.User = "a" }, func(s *Settings) { s.Share = "abc" }, func(s *Settings) { s.SSID = "changed" }, func(s *Settings) { s.Path = "../path" }, func(s *Settings) { s.Path = "a\\b" }} {
		v := old.redacted()
		change(&v)
		if _, err := merge(old, v); err == nil {
			t.Fatal("bad change")
		}
	}
}
func TestVolumePolicy(t *testing.T) {
	raw := "1 2 8:13 / /mnt/media_rw/emulated rw shared:1 - exfat /dev/sda13 rw\n"
	if _, e := volumes(raw, true); e == nil {
		t.Fatal("missing")
	}
	if v, e := volumes(raw, false); e != nil || len(v) != 1 {
		t.Fatal(v, e)
	}
	raw += "4 2 179:1 / /mnt/media_rw/alt rw shared:1 - exfat /dev/mmcblk1p1 rw\n"
	if v, e := volumes(raw, true); e != nil || len(v) != 2 || v[1].id != "4:179:1" {
		t.Fatal(v, e)
	}
	if _, e := volumes(raw+raw, true); e == nil {
		t.Fatal("ambiguous")
	}
}
func TestRecovery(t *testing.T) {
	for _, kind := range []string{"resume", "changed", "cancelled", "disabled", "finished"} {
		r := record{ID: "work", Pending: kind != "finished", Cancel: kind == "cancelled", Revision: "same"}
		c := controller{dir: t.TempDir(), last: r}
		if e := c.writeState(); e != nil {
			t.Fatal(e)
		}
		d := controller{dir: c.dir, cfg: profile{Settings: sample(), Revision: "same"}}
		d.cfg.Resume = kind != "disabled"
		if kind == "changed" {
			d.cfg.Revision = "other"
		}
		if d.recoverState() != nil || d.resume != (kind == "resume") {
			t.Fatal(kind)
		}
	}
}
func TestAtomicFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg")
	for _, v := range []string{"first", "last"} {
		if save(path, v) != nil {
			t.Fatal("save")
		}
		var got string
		if load(path, &got) != nil || got != v {
			t.Fatal(got)
		}
	}
	if e := os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if load(path, new(string)) == nil {
		t.Fatal("read public secret")
	}
}
func TestAuto(t *testing.T) {
	var a chargeCycle
	start := time.Now()
	tick := func(n int, s string) bool {
		return a.tick(start.Add(time.Duration(n)*time.Second), true, true, false, s)
	}
	if tick(0, "idle") || tick(14, "idle") || !tick(15, "idle") || tick(16, "changed") || !tick(75, "changed") || tick(136, "cancelled") || tick(300, "failed") {
		t.Fatal(a)
	}
	a.tick(start, false, true, false, "")
	if tick(400, "idle") || !tick(415, "idle") || tick(600, "verified") {
		t.Fatal(a)
	}
}
func TestCancelCountdown(t *testing.T) {
	c := controller{dir: t.TempDir(), work: func(context.Context, func(archive.Progress)) error { t.Error("unexpected work"); return nil }}
	c.begin(context.Background(), "charge", 5, nil)
	c.handle(context.Background(), "cancel")
	c.wg.Wait()
	if c.current.phase != "cancelled" || c.last.Pending || !c.last.Cancel || !c.suppressCharge {
		t.Fatal(c.last)
	}
}
func TestPairAPI(t *testing.T) {
	for _, fail := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		p := &pairSession{cancel, "https://camera", "random"}
		c := controller{cfg: profile{Settings: sample(), Revision: "old"}, dir: t.TempDir(), pair: p}
		c.work = func(context.Context, func(archive.Progress)) error {
			if fail {
				return errors.New("test failed")
			}
			return nil
		}
		h := c.handler(ctx, context.Background(), p)
		request := func(method, token, origin string, s Settings) *httptest.ResponseRecorder {
			body, _ := json.Marshal(s)
			r := httptest.NewRequest(method, p.url+"/settings", bytes.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, r)
			return rr
		}
		if request("GET", "bad", "", sample()).Code != 403 || request("POST", p.token, "https://bad", sample()).Code != 403 {
			t.Fatal("auth")
		}
		got := request("GET", p.token, "", sample())
		if got.Code != 200 || strings.Contains(got.Body.String(), "test-password") || strings.Contains(got.Body.String(), "test-wifikey") {
			t.Fatal("redaction")
		}
		next := sample()
		next.Path = "new"
		if request("POST", p.token, p.url, next).Code != 202 {
			t.Fatal("update")
		}
		if request("POST", p.token, p.url, next).Code == 202 {
			t.Fatal("token replay")
		}
		c.wg.Wait()
		if (c.cfg.Path == "new") == fail {
			t.Fatal("bad commit")
		}
		cancel()
	}
}

func TestManualCancellationOverridesRecovery(t *testing.T) {
	c := controller{dir: t.TempDir(), cfg: profile{Settings: sample(), Revision: "same"}}
	c.cfg.Resume = true
	c.begin(context.Background(), "start", 30, nil)
	c.handle(context.Background(), "cancel")
	c.wg.Wait()
	next := controller{dir: c.dir, cfg: c.cfg}
	if e := next.recoverState(); e != nil || next.resume || next.last.Phase != "cancelled" {
		t.Fatal(e, next.last)
	}
}

func TestProcessInterruptionReplansWithoutReportingSuccess(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	running := make(chan struct{})
	c := controller{dir: t.TempDir(), cfg: profile{Settings: sample(), Revision: "r1"}}
	c.cfg.Resume = true
	c.work = func(ctx context.Context, _ func(archive.Progress)) error {
		close(running)
		<-ctx.Done()
		return ctx.Err()
	}
	c.handle(ctx, "start")
	<-running
	stop()
	c.wg.Wait()
	next := controller{dir: c.dir, cfg: c.cfg}
	if e := next.recoverState(); e != nil || !next.resume || next.current.phase != "interrupted" {
		t.Fatal(e, next.last)
	}
}
func TestNoDispatchOnJournalFailure(t *testing.T) {
	c := controller{dir: filepath.Join(t.TempDir(), "absent"), work: func(context.Context, func(archive.Progress)) error { t.Error("ran with no durable state"); return nil }}
	c.handle(context.Background(), "start")
	if c.current.phase != "save_failed" || c.cancel != nil {
		t.Fatal(c.current)
	}
}
func TestNetworkRawKey(t *testing.T) {
	cfg := sample()
	cfg.WiFiKey = strings.Repeat("A", 64)
	if e := cfg.validate(); e != nil {
		t.Fatal(e)
	}
	cfg.WiFiKey = strings.Repeat("!", 64)
	if cfg.validate() == nil {
		t.Fatal("bad raw key")
	}
}

func TestCardID(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "class/block/mmcblk1/device")
	if e := os.MkdirAll(p, 0700); e != nil {
		t.Fatal(e)
	}
	var last string
	for _, part := range []string{"1", "2"} {
		raw := strings.Repeat(part, 32)
		if e := os.WriteFile(filepath.Join(p, "cid"), []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		id, e := getID(context.Background(), "/dev/mmcblk1p1", root)
		if e != nil || id == last || strings.Contains(id, raw) {
			t.Fatal(id, e)
		}
		alias, e := getID(context.Background(), "/dev/block/mmcblk1p1", root)
		if e != nil || id != alias {
			t.Fatal(alias, e)
		}
		last = id
	}
	if _, e := getID(context.Background(), "/dev/sda13", root); e == nil {
		t.Fatal("internal disk as card")
	}
}

func TestPhoneSummary(t *testing.T) {
	ctx := context.Background()
	p := &pairSession{func() {}, "https://camera", "key"}
	c := controller{pair: p, cfg: profile{Settings: sample(), Revision: "private-revision"}, history: []record{{Revision: "private-revision", FailedFile: "private-folder/video.mp4", Phase: "paused"}}}
	h := c.handler(ctx, ctx, p)
	for _, token := range []string{"wrong", "key"} {
		r := httptest.NewRequest("GET", p.url+"/overview", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		if token != "key" {
			if rr.Code != 403 {
				t.Fatal(rr.Code)
			}
			continue
		}
		data := rr.Body.String()
		if rr.Code != 200 || !strings.Contains(data, "video.mp4") || strings.Contains(data, "private-") || strings.Contains(data, "test-password") || strings.Contains(data, "test-wifikey") {
			t.Fatal(data)
		}
	}
	cfg := sample()
	cfg.Days = -1
	if cfg.validate() == nil {
		t.Fatal("bad window")
	}
	cfg.Days = 7
	cfg.DateFolder = "../"
	if cfg.validate() == nil {
		t.Fatal("bad layout")
	}
}
