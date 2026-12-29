package main

import (
	"bytes"
	"camera-backup/archive"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTwoPagesCannotStopEachOthersClipOrRelease(t *testing.T) {
	p := &pairSession{func() {}, "https://camera", "token"}
	stopped := false
	c := controller{pair: p, clipStatus: "recording", clipOwner: "phone", clipID: "new", clipStop: func() { stopped = true }}
	c.ticket = ticket{pair: p, owner: "phone", code: "once", file: archive.Entry{ID: "file", Name: "a.mp4"}, expires: time.Now().Add(time.Minute)}
	ctx := context.Background()
	other := c.liveFor(ctx, "pc")
	if other.ClipID != "" || other.Clip != "other" || other.ReleaseCode != "" || other.ReleaseID != "" {
		t.Fatal("cross-page disclosure")
	}
	owner := c.liveFor(ctx, "phone")
	if owner.ClipID != "new" || owner.ReleaseCode != "once" {
		t.Fatal("missing owner controls")
	}
	for _, q := range []request{{Client: "pc", ID: "new"}, {Client: "phone", ID: "old"}, {}} {
		q.Action = "stopRecord"
		if _, ok := c.perform(ctx, q); ok || stopped {
			t.Fatal("invalid stop")
		}
	}
	if c.releaseOne(ctx, request{Client: "pc", ID: "file", Op: "a.mp4", Key: "once"}) || c.ticket.code != "once" {
		t.Fatal("another page consumed confirmation")
	}
	if _, ok := c.perform(ctx, request{Action: "stopRecord", Client: "phone", ID: "new"}); !ok || !stopped {
		t.Fatal("owner unable to stop")
	}
}

func TestStaleWebActionDoesNotCancelNextJob(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	p := &pairSession{func() {}, "https://camera", "token"}
	c := controller{pair: p, dir: t.TempDir(), work: func(ctx context.Context, report func(archive.Progress)) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	if !c.remoteStart(ctx, "start") {
		t.Fatal("start")
	}
	old := c.controlKey
	c.handle(ctx, "cancel")
	c.wg.Wait()
	if !c.remoteStart(ctx, "start") {
		t.Fatal("start next")
	}
	h := c.handler(ctx, ctx, p)
	send := func(key string) int {
		r := httptest.NewRequest("POST", p.url+"/manage", strings.NewReader(`{"Action":"cancel","Expected":"`+key+`"}`))
		r.Header.Set("Origin", p.url)
		r.Header.Set("Authorization", "Bearer token")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if send(old) != 412 || send("") != 412 {
		t.Error("stale action accepted")
	}
	c.mu.Lock()
	fresh := c.controlKey
	cancelled := c.last.Cancel
	c.mu.Unlock()
	if cancelled || send(fresh) != 200 {
		t.Error("target changed")
	}
	stop()
	c.wg.Wait()
}

func TestRecordingStorageFailsClosed(t *testing.T) {
	const internal = "1 2 8:13 / /mnt/media_rw/emulated rw shared:1 - exfat /dev/sda13 rw\n"
	const card = "3 4 179:1 / /mnt/media_rw/sd rw shared:1 - exfat /dev/mmcblk1p1 rw\n"
	if m, e := storageMounts(internal); e != nil || len(m) != 1 {
		t.Fatal(m, e)
	}
	if m, e := storageMounts(internal + card); e != nil || len(m) != 2 {
		t.Fatal(m, e)
	}
	for _, raw := range []string{"", internal + card + card, internal + strings.ReplaceAll(card, "mmcblk1p1", "unknown")} {
		if _, e := storageMounts(raw); e == nil {
			t.Fatal("ambiguous storage treated as internal only")
		}
	}
}

func TestSavingSettingsCannotReenableDeniedNetwork(t *testing.T) {
	s := sample()
	p := profile{Settings: s, Revision: "current", Networks: []savedNetwork{{SSID: s.SSID, Trusted: false}}}
	c := controller{cfg: p, dir: t.TempDir(), work: func(context.Context, func(archive.Progress)) error { return nil }}
	if c.begin(context.Background(), "configure", 0, &s) {
		c.wg.Wait()
		t.Fatal("saving settings bypassed the Wi-Fi backup switch")
	}
}

func TestSettingsStaleAfterWiFiChange(t *testing.T) {
	ctx := context.Background()
	p := &pairSession{func() {}, "https://camera", "token"}
	s := sample()
	c := controller{dir: t.TempDir(), pair: p, settingsKey: "original", cfg: profile{Settings: s, Revision: "test"}}
	c.cfg.rememberPrimary()
	h := c.handler(ctx, ctx, p)
	saveForm := func(version string) int {
		raw, _ := json.Marshal(s.redacted())
		r := httptest.NewRequest("POST", p.url+"/settings", bytes.NewReader(raw))
		r.Header.Set("Origin", p.url)
		r.Header.Set("Authorization", "Bearer token")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Settings-Version", version)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		return rr.Code
	}
	if _, ok := c.perform(ctx, request{Action: "wifi", Op: "deny", SSID: s.SSID}); !ok {
		t.Fatal("deny")
	}
	if saveForm("original") != 412 || saveForm(c.settingsKey) != 423 || c.cfg.allowed(s.SSID) || c.pair != p {
		t.Fatal("stale form changed network permissions or closed the session")
	}
}
