package main

import (
	"camera-backup/archive"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestHistoryAndPreviewRecovery(t *testing.T) {
	cfg := profile{Settings: sample(), Revision: "test"}
	c := controller{cfg: cfg, dir: t.TempDir()}
	c.work = func(ctx context.Context, report func(archive.Progress)) error {
		report(archive.Progress{Phase: "recheck", Count: 3, Index: 3, Total: 3000, Bytes: 3000, Sent: 400, Free: 20000, SpaceKnown: true, Verified: 3, Uploaded: 1, Existing: 2, Snapshot: &archive.Summary{Stamps: map[string]bool{"stamp": true}}})
		return nil
	}
	for i := 0; i < 35; i++ {
		c.handle(context.Background(), "start")
		c.wg.Wait()
	}
	d := controller{cfg: cfg, dir: c.dir}
	d.loadDashboard()
	if len(d.history) != historySize || d.history[0].Verified != 3 || d.history[0].Existing != 2 || d.history[0].Size != 1000 || !d.index["stamp"] || d.dash.Free != 20000 {
		t.Fatal("missing summary", d.dash, len(d.history))
	}
	d.cfg.Revision = "new"
	d.index = nil
	d.loadDashboard()
	if d.index != nil || d.dash.Free != -1 {
		t.Fatal("cross-target estimate")
	}
}
func TestPauseAndRecover(t *testing.T) {
	started := make(chan struct{})
	c := controller{cfg: profile{Settings: sample(), Revision: "same"}, dir: t.TempDir()}
	c.work = func(ctx context.Context, report func(archive.Progress)) error {
		report(archive.Progress{Phase: "upload", Count: 1, Total: 300, Bytes: 20})
		close(started)
		<-ctx.Done()
		return context.Cause(ctx)
	}
	c.handle(context.Background(), "start")
	<-started
	c.handle(context.Background(), "pause")
	c.wg.Wait()
	d := controller{cfg: c.cfg, dir: c.dir}
	if d.recoverState() != nil || d.current.phase != "paused" || d.resume {
		t.Fatal(d.last)
	}
	if !strings.Contains(c.summary(), "paused") {
		t.Fatal(c.summary())
	}
}
func TestWireRate(t *testing.T) {
	var d dashboard
	var m meter
	now := time.Now()
	m.sample(now, archive.Progress{Total: 300}, &d)
	m.sample(now.Add(time.Second), archive.Progress{Total: 300, Bytes: 150, Wire: 50}, &d)
	if d.Rate != 50 || d.ETA < 1 || d.ETA > 2 {
		t.Fatal(d)
	}
}

func TestDeviceReasons(t *testing.T) {
	for e, want := range map[error]string{errUnplugged: "power", errLow: "low", errHot: "hot", errShooting: "shooting"} {
		if outcome(e) != want {
			t.Error(want)
		}
	}
}

func TestExtraRetryBound(t *testing.T) {
	c := controller{last: record{At: 10, Trigger: "newmedia", Phase: "unreachable"}, extraAttempts: 1}
	if c.extraDue(time.Unix(69, 0)) || !c.extraDue(time.Unix(70, 0)) {
		t.Error("backoff")
	}
	c.extraAttempts = 3
	if c.extraDue(time.Unix(1000, 0)) {
		t.Error("retry limit")
	}
	c.extraAttempts = 1
	c.last.Phase = "auth"
	if c.extraDue(time.Unix(1000, 0)) {
		t.Error("credentials")
	}
}

func TestDiscardNeverRestartsAsUpload(t *testing.T) {
	cfg := profile{Settings: sample(), Revision: "one"}
	cfg.Resume = true
	c := controller{dir: t.TempDir(), cfg: cfg, last: record{ID: "a", Phase: "paused", Revision: "one"}}
	started := make(chan struct{})
	c.work = func(ctx context.Context, _ func(archive.Progress)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	c.handle(ctx, "cancel")
	<-started
	check := func() {
		d := controller{dir: c.dir, cfg: cfg}
		if d.recoverState() != nil || d.resume || !d.suppressCharge || d.current.phase != "paused" {
			t.Errorf("unsafe discard recovery: %+v", d.last)
		}
	}
	check()
	stop()
	c.wg.Wait()
	check()
}
func TestProbeSpaceIsolation(t *testing.T) {
	for _, mode := range []string{"failed", "unknown", "known"} {
		c := controller{dir: t.TempDir(), cfg: profile{Settings: sample(), Revision: "old"}, dash: dashboard{Free: 123, LastCheck: 10}}
		s := sample()
		s.Path = "new"
		c.work = func(ctx context.Context, report func(archive.Progress)) error {
			report(archive.Progress{Phase: "validating", Free: 456, SpaceKnown: mode != "unknown"})
			if mode == "failed" {
				return errRestore
			}
			return nil
		}
		if !c.begin(context.Background(), "configure", 0, &s) {
			t.Fatal("setup")
		}
		c.wg.Wait()
		if c.dash.Free != map[string]int64{"failed": 123, "unknown": -1, "known": 456}[mode] {
			t.Error(mode, c.dash)
		}
	}
}

func TestCleanupFailureAllowsDiscardRetry(t *testing.T) {
	c := controller{dir: t.TempDir(), cfg: profile{Settings: sample(), Revision: "r"}, last: record{Phase: "paused", Revision: "r"}, suppressCharge: true}
	calls := 0
	c.work = func(ctx context.Context, report func(archive.Progress)) error {
		calls++
		if calls == 1 {
			return errNetwork
		}
		return nil
	}
	c.handle(context.Background(), "discard")
	c.wg.Wait()
	if c.current.phase != "cleanup_failed" || !c.pausedJob() {
		t.Fatal(c.current)
	}
	c.handle(context.Background(), "discard")
	c.wg.Wait()
	if c.current.phase != "cancelled" || c.pausedJob() || calls != 2 {
		t.Fatal(c.current)
	}
}

func TestSavingSameSettingsPreservesIndex(t *testing.T) {
	s := sample()
	c := controller{dir: t.TempDir(), cfg: profile{Settings: s, Revision: "same"}, index: map[string]bool{"file": true}}
	c.work = func(context.Context, func(archive.Progress)) error { return nil }
	c.begin(context.Background(), "configure", 0, &s)
	c.wg.Wait()
	if c.cfg.Revision != "same" || !c.index["file"] {
		t.Fatal("unchanged target lost its resume identity")
	}
}

func TestLongHistorySurvivesRestart(t *testing.T) {
	c := controller{dir: t.TempDir()}
	for i := 0; i < historySize; i++ {
		c.last = record{Phase: "failed", ID: id()}
		c.failedFile = strings.Repeat("folder/", 160) + "clip.mp4"
		if err := c.finishRecord("failed"); err != nil {
			t.Fatal(err)
		}
	}
	d := controller{dir: c.dir}
	d.loadDashboard()
	if len(d.history) != historySize || d.history[0].FailedFile != c.failedFile {
		t.Fatal("history truncated")
	}
}

func TestSegmentBatchScope(t *testing.T) {
	c := controller{cfg: profile{Settings: sample()}, dash: dashboard{Scanned: true}}
	if !options(c.cfg.Settings).Dashcam {
		t.Fatal("segment handling must not require a user switch")
	}
	for i := 0; i < 600; i++ {
		state := "pending"
		if i%3 == 0 {
			state = "verified"
		}
		c.catalog = append(c.catalog, archive.Entry{ID: fmt.Sprint(i), State: state})
	}
	keys := c.segmentBatch()
	if len(keys) != 256 || keys[0] != "1" || keys[255] != "383" {
		t.Fatal("batch scope", len(keys))
	}
	c.cfg.MirrorSSID = "different"
	if len(c.segmentBatch()) != 0 {
		t.Fatal("reused index across routes")
	}
}

// The dashboard must reflect the audit, not the ordinary backup filters.
func TestAuditCountsMissingAndDifferentCopies(t *testing.T) {
	for _, trigger := range []string{"audit", "auditall", "auditcard"} {
		t.Run(trigger, func(t *testing.T) {
			c := controller{cfg: profile{Settings: sample(), Revision: "one"}, dir: t.TempDir()}
			c.work = func(_ context.Context, report func(archive.Progress)) error {
				report(archive.Progress{Phase: "recheck", Count: 4, Total: 12, Snapshot: &archive.Summary{
					Entries: []archive.Entry{{ID: "a", State: "verified"}, {ID: "b", State: "missing"}, {ID: "c", State: "missing"}, {ID: "d", State: "mismatch"}},
					Stamps:  map[string]bool{"a": true}, Pending: 3,
				}})
				return archive.ErrVerify
			}
			c.handle(context.Background(), trigger)
			c.wg.Wait()
			v := c.live(context.Background())
			if v.Phase != "mismatch" || v.Dashboard.AuditMissing != 2 || v.Dashboard.AuditDifferent != 1 || v.ReportReady != fullAudit(trigger) {
				t.Fatal("incorrect audit totals", v.Dashboard)
			}
			c.work = func(context.Context, func(archive.Progress)) error { return archive.ErrEmpty }
			c.handle(context.Background(), "start")
			c.wg.Wait()
			if c.dash.AuditMissing != 0 || c.dash.AuditDifferent != 0 {
				t.Fatal("stale audit counts")
			}
		})
	}
}
