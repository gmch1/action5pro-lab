package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"camera-backup/archive"
)

const historySize = 32

type totals struct {
	Size, Sent, Resumed          int64
	Uploaded, Existing, Verified int
}
type dashboard struct {
	totals
	Pending                       int
	AuditMissing, AuditDifferent  int
	PendingBytes, Free, Rate, ETA int64
	Files                         int
	Scanned                       bool
	LastCheck                     int64
}
type meter struct {
	began, sampled time.Time
	prior          int64
}

func (m *meter) sample(now time.Time, p archive.Progress, d *dashboard) {
	if p.SpaceKnown {
		d.Free = int64(p.Free)
		d.LastCheck = now.Unix()
	}
	if p.Total <= 0 {
		return
	}
	d.totals = totals{p.Total / 3, p.Sent, p.Offset, p.Uploaded, p.Existing, p.Verified}
	d.Files = p.Count
	if m.began.IsZero() {
		m.began = now
		m.sampled = now
	}
	dt := now.Sub(m.sampled).Seconds()
	if dt >= .35 {
		d.Rate = int64(float64(p.Wire-m.prior) / dt)
		m.prior = p.Wire
		m.sampled = now
		if p.Bytes > 0 && p.Bytes < p.Total {
			d.ETA = 1 + int64(now.Sub(m.began).Seconds()*float64(p.Total-p.Bytes)/float64(p.Bytes))
		}
	}
}

type cache struct {
	Flat            bool
	Issues          map[string]string
	Revision        string
	Stamps          map[string]bool
	Free, LastCheck int64
}

func (c *controller) loadDashboard() {
	c.dash.Free = -1
	if c.dir == "" || c.lab {
		return
	}
	var records []record
	if loadLimited(filepath.Join(c.dir, "history.json"), &records, 1<<20) == nil {
		c.history = records
	}
	if len(c.history) > historySize {
		c.history = c.history[:historySize]
	}
	var x cache
	b, e := os.ReadFile(filepath.Join(c.dir, "index.json"))
	// The legacy cache contains neither a destination nor a network identity.
	if c.cfg.MirrorSSID == "" && e == nil && len(b) < 4<<20 && json.Unmarshal(b, &x) == nil && x.Flat && x.Revision == c.cfg.Revision {
		c.index = x.Stamps
		c.issues = x.Issues
		c.dash.Free = x.Free
		c.dash.LastCheck = x.LastCheck
	}
}
func (c *controller) finishRecord(phase string) error {
	// A missing copy and a corrupt copy both fail verification. Report the
	// distinction once, using the merged results for the requested scope.
	if phase == "mismatch" && auditing(c.trigger) && c.complete != nil {
		for _, entry := range c.complete.Entries {
			switch entry.State {
			case "missing":
				c.dash.AuditMissing++
			case "mismatch":
				c.dash.AuditDifferent++
			}
		}
	}
	c.last.totals = c.dash.totals
	c.last.Duration = max(0, c.last.At-c.last.Started)
	if phase == "empty" {
		c.last.totals = totals{}
	}
	if phase == "empty" && c.complete == nil && !fullAudit(c.trigger) {
		c.catalog = nil
		c.dash.Size = 0
		c.last.Size = 0
		c.dash.Files = 0
		c.dash.Pending = 0
		c.dash.PendingBytes = 0
		c.dash.Scanned = true
	}
	if phase != "verified" && phase != "empty" {
		c.last.FailedFile = c.failedFile
	}
	if c.writeState() != nil {
		return errJournal
	}
	c.dash.Rate = 0
	c.dash.ETA = 0
	c.history = append([]record{c.last}, c.history[:min(len(c.history), historySize-1)]...)
	if c.dir == "" || c.lab {
		return nil
	}
	if save(filepath.Join(c.dir, "history.json"), c.history) != nil {
		return errJournal
	}
	if fullAudit(c.trigger) {
		c.dash.Scanned = false
		if c.complete != nil && (phase == "verified" || phase == "empty" || phase == "mismatch") {
			c.fullReport = c.complete.Entries
		}
		return nil
	}
	if c.complete != nil && (phase == "verified" || phase == "empty" || phase == "mismatch" && c.trigger == "audit") {
		if len(c.last.Keys) == 0 {
			c.index = c.complete.Stamps
			c.catalog = c.complete.Entries
			c.dash.Files = len(c.catalog)
			c.issues = map[string]string{}
			for i, r := range c.catalog {
				if c.index[r.ID] {
					c.catalog[i].State = "verified"
				} else {
					c.issues[r.ID] = r.State
				}
			}
			c.dash.Pending = c.complete.Pending
			c.dash.PendingBytes = c.complete.PendingBytes
			if phase == "verified" {
				c.dash.Pending = 0
				c.dash.PendingBytes = 0
			}
			c.dash.Scanned = true
		} else {
			next := map[string]bool{}
			for k := range c.index {
				next[k] = true
			}
			for k := range c.complete.Stamps {
				next[k] = true
				delete(c.issues, k)
			}
			c.index = next
			c.dash.Pending = 0
			c.dash.PendingBytes = 0
			for i, r := range c.catalog {
				if next[r.ID] {
					c.catalog[i].State = "verified"
				} else {
					c.dash.Pending++
					c.dash.PendingBytes += r.Size
				}
			}
			c.dash.Files = len(c.catalog)
		}
		if len(c.index) <= 80000 {
			if save(filepath.Join(c.dir, "index.json"), cache{true, c.issues, c.cfg.Revision, c.index, c.dash.Free, c.dash.LastCheck}) != nil {
				return errJournal
			}
		}
	}
	return nil
}
func (c *controller) displayTrigger() string {
	if c.cancel == nil && (c.pausedJob() || c.trigger == "") {
		return c.last.Trigger
	}
	return c.trigger
}
func (c *controller) summary() string {
	d := c.dash
	if !d.Scanned {
		d.Pending = -1
	}
	if time.Since(c.meter.sampled) > 3*time.Second {
		d.Rate = 0
		d.ETA = 0
	}
	var b strings.Builder
	fmt.Fprintf(&b, "D1 %d %d %d %d %d %d %d %d %d %d %d %d\n", d.Pending, d.PendingBytes, d.Free, d.Size, d.Sent, d.Rate, d.ETA, d.Files, d.Verified, d.Uploaded, d.Existing, d.Resumed)
	if auditing(c.displayTrigger()) {
		fmt.Fprintln(&b, "audit")
	}
	for _, r := range c.history {
		fmt.Fprintf(&b, "%s %s %d %d %d %d %d %d %d %d\n", time.Unix(r.At, 0).Format("01-02_15:04"), r.Phase, r.Size, r.Sent, r.Count, r.Verified, r.Uploaded, r.Existing, r.Duration, r.Resumed)
	}
	b.WriteString(".\n")
	return b.String()
}

// Previews use local metadata only. Explicit audits always read the target.
func (c *controller) refresh(ctx context.Context) {
	c.mu.Lock()
	if c.inhibited() || c.cancel != nil || c.wifiBusy() || c.cfg.validate() != nil {
		c.mu.Unlock()
		return
	}
	cfg, prev, priorID := c.cfg, c.index, c.last.ID
	ssid := c.wifi.current.name
	if ssid == "" {
		ssid = cfg.SSID
	}
	dir, lab := c.dir, c.lab
	c.mu.Unlock()
	if !lab && dir != "" {
		prev = loadReceipts(dir, cfg, ssid).stamps
	}
	var snap archive.Summary
	src, _, e := sources(ctx, cfg.Settings, c.lab)
	if e == nil {
		snap, e = archive.Preview(ctx, src, options(cfg.Settings), prev)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Revision != cfg.Revision || c.cfg.Settings != cfg.Settings || c.last.ID != priorID || c.cancel != nil ||
		c.wifiBusy() || c.inhibited() || cfg.routeToMirror(ssid) != cfg.routeToMirror(c.wifi.current.name) {
		return
	}
	c.dash.Scanned = e == nil
	if e != nil {
		c.catalog = nil
		return
	}
	c.index = prev
	c.catalog = snap.Entries
	for i, row := range c.catalog {
		if state := c.issues[row.ID]; state != "" && !prev[row.ID] {
			c.catalog[i].State = state
		}
	}
	c.dash.Files = snap.Files
	c.dash.Pending = snap.Pending
	c.dash.PendingBytes = snap.PendingBytes
	c.dash.Size = snap.Size
	// A new, sealed file appeared after the last successful or empty run.
	if cfg.inWindow(time.Now()) && cfg.Charging && c.chargeReady && externalPower() && !c.suppressCharge && !c.lab && c.pair == nil && snap.Pending > 0 &&
		c.last.Revision == cfg.Revision && c.extraDue(time.Now()) {
		c.begin(ctx, "newmedia", 5, nil)
	}
}
func (c *controller) previews(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		c.refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-c.rescan:
		case <-ticker.C:
		}
	}
}
func options(s Settings) archive.Options {
	var since time.Time
	if s.Days > 0 {
		since = time.Now().Add(-time.Duration(s.Days) * 24 * time.Hour)
	}
	return archive.Options{Flat: true, Dashcam: true, MBps: s.MBps, Since: since, Photos: s.Photos, Sidecars: s.Sidecars, KeepBoth: true}
}

func retryable(phase string) bool {
	switch phase {
	case "changed", "hot", "low", "shooting", "power", "deferred", "network", "storage", "failed", "unreachable", "interrupted":
		return true
	}
	return false
}
func (c *controller) extraDue(now time.Time) bool {
	age := now.Unix() - c.last.At
	if c.last.Phase == "verified" || c.last.Phase == "empty" {
		return age >= 30
	}
	return c.last.Trigger == "newmedia" && c.extraAttempts > 0 && c.extraAttempts < 3 && age >= 60 && retryable(c.last.Phase)
}

// Supplemental batches cap the number of new clips per job.
// A routed profile can point at a different NAS since the previous run.
func (c *controller) segmentBatch() []string {
	if c.cfg.MirrorSSID != "" || !c.dash.Scanned {
		return nil
	}
	const limit = 256
	keys := make([]string, 0, min(len(c.catalog), limit))
	for _, r := range c.catalog {
		if r.State == "verified" {
			continue
		}
		keys = append(keys, r.ID)
		if len(keys) == limit {
			break
		}
	}
	return keys
}
