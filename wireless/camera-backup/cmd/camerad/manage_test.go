package main

import (
	"camera-backup/archive"
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWindow(t *testing.T) {
	s := Settings{StartHour: 22, EndHour: 6}
	for _, h := range []int{0, 5, 6, 12, 22, 23} {
		if s.inWindow(time.Date(2000, 1, 1, h, 0, 0, 0, time.UTC)) != (h < 6 || h >= 22) {
			t.Fatal(h)
		}
	}
}
func TestSelectNeverWidens(t *testing.T) {
	c := controller{dir: t.TempDir(), cfg: profile{Settings: sample(), Revision: "one"}, catalog: []archive.Entry{{ID: "ok"}, {ID: "not-selected"}}}
	c.work = func(context.Context, func(archive.Progress)) error { return archive.ErrPaused }
	ctx := context.Background()
	for _, v := range [][]string{nil, {"bad"}, {"ok", "ok"}} {
		if _, ok := c.perform(ctx, request{Action: "selected", Keys: v}); ok {
			t.Fatal(v)
		}
	}
	if _, ok := c.perform(ctx, request{Action: "selected", Keys: []string{"ok"}}); !ok {
		t.Fatal("valid selection")
	}
	c.wg.Wait()
	if !c.begin(ctx, "start", 0, nil) {
		t.Fatal("resume")
	}
	c.wg.Wait()
	if len(c.last.Keys) != 1 || c.last.Keys[0] != "ok" {
		t.Fatal(c.last)
	}
}
func TestManageAuth(t *testing.T) {
	ctx := context.Background()
	p := &pairSession{func() {}, "https://camera", "abc"}
	c := controller{pair: p, catalog: []archive.Entry{{ID: "a", Name: "x", Source: "secret"}}}
	h := c.handler(ctx, ctx, p)
	for _, k := range []string{"missing", "bad-origin", "valid"} {
		r := httptest.NewRequest("POST", p.url+"/manage", strings.NewReader(`{"Action":"files"}`))
		if k != "missing" {
			r.Header.Set("Authorization", "Bearer abc")
		}
		if k != "bad-origin" {
			r.Header.Set("Origin", p.url)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if (w.Code == 200) != (k == "valid") || strings.Contains(w.Body.String(), "secret") {
			t.Fatal(k, w.Code, w.Body.String())
		}
	}
}

func TestAdditionalDestinations(t *testing.T) {
	s := sample()
	s.MirrorHost = "192.168.1.11"
	s.MirrorPath = "backup"
	s.MirrorShare = "video"
	s.MirrorUser = "test"
	s.MirrorPassword = "secret"
	s.Notice = "webhook"
	s.NoticeURL = "https://example.invalid/test"
	if s.validate() != nil || s.secondary().validate() != nil {
		t.Fatal("bad mirror")
	}
	redacted := s.redacted()
	if redacted.MirrorPassword != "" || redacted.NoticeURL != "" {
		t.Fatal("leak")
	}
	if got, e := merge(s, redacted); e != nil || got != s {
		t.Fatal("reuse")
	}
	redacted.MirrorHost = "192.168.1.12"
	if _, e := merge(s, redacted); e == nil {
		t.Fatal("cross-target password")
	}
	next := s.redacted()
	next.Protocol = "dav"
	if _, e := merge(s, next); e == nil {
		t.Fatal("cross-protocol password")
	}
	next = sample()
	next.Protocol = "nfs"
	next.User = "1000-1000"
	next.Password = ""
	next.Share = "/volume/shots"
	if next.validate() != nil {
		t.Fatal("NFS")
	}
	next.User = "0-0"
	if next.validate() == nil {
		t.Fatal("NFS root")
	}
}

func TestReturnToPairAfterRemoteJob(t *testing.T) {
	p := &pairSession{func() {}, "https://camera", "abc"}
	c := controller{pair: p, dir: t.TempDir(), current: progress{phase: "pairing"}, work: func(context.Context, func(archive.Progress)) error { return nil }}
	ctx := context.Background()
	if !c.remoteStart(ctx, "start") {
		t.Fatal("no job")
	}
	c.wg.Wait()
	if !strings.HasPrefix(c.handle(ctx, "pair"), "v1 pairing ") || c.current.phase != "verified" {
		t.Fatal("cannot reopen QR")
	}
}

func TestFullAuditDoesNotChangeSelection(t *testing.T) {
	c := controller{dir: t.TempDir(), cfg: profile{Settings: sample(), Revision: "r"}, index: map[string]bool{"old": true}}
	c.work = func(_ context.Context, report func(archive.Progress)) error {
		report(archive.Progress{Phase: "recheck", Total: 300, Count: 2, Index: 2, Snapshot: &archive.Summary{Entries: []archive.Entry{{Name: "a"}, {Name: "b"}}}})
		return nil
	}
	c.handle(context.Background(), "auditall")
	c.wg.Wait()
	if len(c.fullReport) != 2 || !c.index["old"] || c.cfg.Photos || c.cfg.SD || c.cfg.Sidecars {
		t.Fatal("audit changed backup selection")
	}
}

func TestStopPausedAuditLeavesUploadsAlone(t *testing.T) {
	c := controller{dir: t.TempDir(), cfg: profile{Revision: "test", Settings: sample()},
		last: record{ID: "a", Revision: "test", Trigger: "auditcard", Phase: "paused"}, current: progress{phase: "pairing"}}
	ctx := context.Background()
	v := c.live(ctx)
	if v.Phase != "paused" || !auditing(v.Trigger) || !strings.Contains(c.summary(), "\naudit\n") {
		t.Fatal("lost check context")
	}
	c.work = func(context.Context, func(archive.Progress)) error {
		t.Error("unexpected transfer or cleanup")
		return nil
	}
	if !c.begin(ctx, "discard", 0, nil) {
		t.Fatal("stop failed")
	}
	c.wg.Wait()
	if c.current.phase != "cancelled" || c.pausedJob() {
		t.Fatal("still paused")
	}
}
