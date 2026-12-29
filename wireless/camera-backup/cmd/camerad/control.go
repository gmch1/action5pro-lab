package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"camera-backup/archive"
)

type record struct {
	Keys []string
	totals
	Started, Duration            int64
	FailedFile                   string
	ID, Trigger, Phase, Revision string
	At                           int64
	Index, Count                 int
	Pending, Cancel              bool
}
type profile struct {
	Settings
	Revision string
	Networks []savedNetwork
}

func id() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", b)
}

func (c *controller) writeState() error {
	if c.dir == "" || c.lab {
		return nil
	}
	if save(filepath.Join(c.dir, "last.json"), c.last) != nil {
		return errJournal
	}
	return nil
}

// Interrupted cleanup must never turn into a new upload, including old journals.
func (c *controller) pausedJob() bool {
	return c.last.Revision == c.cfg.Revision && (c.last.Phase == "paused" || c.last.Trigger == "discard" && c.last.Phase != "cancelled")
}
func (c *controller) recoverState() error {
	if c.lab {
		return nil
	}
	e := load(filepath.Join(c.dir, "last.json"), &c.last)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil || c.last.ID == "" {
		return errJournal
	}
	if c.pausedJob() {
		c.current = progress{phase: "paused"}
		c.suppressCharge = true
		return nil
	}
	if c.cfg.validate() != nil {
		c.current = progress{phase: "unconfigured"}
		return nil
	}
	if c.last.Pending {
		c.current = progress{phase: "interrupted"}
		c.resume = c.last.Trigger != "discard" && !auditing(c.last.Trigger) && c.last.Revision == c.cfg.Revision && !c.last.Cancel && c.cfg.Resume
	} else if c.last.Revision == c.cfg.Revision {
		phase := "previous"
		if c.last.Phase != "verified" {
			phase = c.last.Phase
		}
		c.current = progress{phase: phase, index: c.last.Index, count: c.last.Count}
	}
	return nil
}
func (c *controller) update(p archive.Progress) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel == nil || c.current.phase == "stopping" && p.Phase != "restoring" {
		return
	}
	if c.trigger == "configure" {
		c.meter.sample(time.Now(), p, &c.probe)
	} else {
		c.meter.sample(time.Now(), p, &c.dash)
	}
	if p.Snapshot != nil {
		c.complete = p.Snapshot
		// An empty plan is not terminal until the power guard and journal finish.
		if p.Total == 0 {
			return
		}
	}
	if p.Total > 0 {
		c.failedFile = p.Name
		c.current = progress{p.Phase, min(99, int(p.Bytes*100/p.Total)), p.Index, p.Count}
	} else {
		c.current.phase = p.Phase
		c.current.percent = int(p.Bytes)
	}
}
func outcome(err error) string {
	switch {
	case err == nil:
		return "verified"
	case errors.Is(err, archive.ErrPaused):
		return "paused"
	case errors.Is(err, archive.ErrDiscard):
		return "cancelled"
	case errors.Is(err, archive.ErrAuth):
		return "auth"
	case errors.Is(err, archive.ErrShare):
		return "share"
	case errors.Is(err, archive.ErrOffline):
		return "unreachable"
	case errors.Is(err, archive.ErrVerify):
		return "mismatch"
	case errors.Is(err, os.ErrPermission):
		return "permission"
	case errors.Is(err, errRestore):
		return "restore_failed"
	case errors.Is(err, errStorage):
		return "storage"
	case errors.Is(err, errNetwork):
		return "network"
	case errors.Is(err, errUnplugged):
		return "power"
	case errors.Is(err, errHot):
		return "hot"
	case errors.Is(err, errLow):
		return "low"
	case errors.Is(err, errShooting):
		return "shooting"
	case errors.Is(err, errUnsafe):
		return "deferred"
	case errors.Is(err, errConfig):
		return "unconfigured"
	case errors.Is(err, errJournal):
		return "save_failed"
	case err == context.Canceled:
		return "cancelled"
	case errors.Is(err, archive.ErrSpace):
		return "full"
	case errors.Is(err, archive.ErrEmpty):
		return "empty"
	case errors.Is(err, archive.ErrConflict):
		return "conflict"
	case errors.Is(err, archive.ErrChanged):
		return "changed"
	default:
		return "failed"
	}
}
func countdown(ctx context.Context, seconds int, interval time.Duration, update func(archive.Progress)) error {
	for i := seconds; i > 0; i-- {
		update(archive.Progress{Phase: "countdown", Bytes: int64(i)})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
	return ctx.Err()
}

// All callers hold c.mu. A start is durable before it can modify the network.
func (c *controller) begin(parent context.Context, trigger string, seconds int, candidate *Settings) bool {
	if c.inhibited() || c.lanBusy || c.wifiBusy() || c.cancel != nil || parent.Err() != nil || c.pair != nil && !c.remote {
		return false
	}
	if candidate != nil && c.cfg.denied(candidate.SSID) {
		return false
	}
	if c.pausedJob() && trigger != "discard" && trigger != "start" && trigger != "check" {
		return false
	}
	// A paused read-only audit owns no uploaded fragments.
	if trigger == "discard" && c.pausedJob() && auditing(c.last.Trigger) {
		previous := c.last
		c.last.Phase = "cancelled"
		c.last.Cancel = true
		c.last.Pending = false
		if c.writeState() != nil {
			c.last = previous
			return false
		}
		c.controlKey = id()
		c.current = progress{phase: "cancelled"}
		return true
	}
	var keys []string
	switch trigger {
	case "newmedia":
		keys = c.segmentBatch()
		if c.cfg.MirrorSSID == "" && len(keys) == 0 {
			return false
		}
	case "selected":
		keys = c.selection
		if len(keys) == 0 || len(keys) > 512 {
			return false
		}
	case "resume", "retry":
		keys = c.last.Keys
	case "start":
		if c.pausedJob() {
			keys = c.last.Keys
			if auditing(c.last.Trigger) {
				trigger = c.last.Trigger
			}
		}
	}
	if c.awake != nil {
		c.awake()
		c.awake = nil
	}
	c.showingQR = false
	c.ticket = ticket{}
	c.powerAt = time.Time{}
	c.retryAt = time.Time{}
	if trigger != "retry" {
		c.retries = 0
	}
	cfg := c.cfg
	if candidate != nil {
		cfg = c.cfg.clone()
		if cfg.Protocol != candidate.Protocol || cfg.Port != candidate.Port || cfg.Host != candidate.Host || cfg.Share != candidate.Share || cfg.User != candidate.User {
			for i := range cfg.Networks {
				cfg.Networks[i].Trusted = false
			}
		}
		if cfg.Settings != *candidate || cfg.Revision == "" {
			cfg.Revision = id()
		}
		cfg.Settings = *candidate
		cfg.rememberPrimary()
	}
	if c.work == nil && cfg.validate() != nil {
		c.current = progress{phase: "unconfigured"}
		return false
	}
	if trigger != "configure" && trigger != "check" {
		previous := c.last
		c.last = record{Keys: keys, Cancel: trigger == "discard", ID: id(), Revision: cfg.Revision, Trigger: trigger, At: time.Now().Unix(), Pending: true, Phase: "started", Started: time.Now().Unix()}
		if c.writeState() != nil {
			c.last = previous
			c.current = progress{phase: "save_failed"}
			return false
		}
	}
	c.probe = dashboard{Free: -1}
	c.meter = meter{}
	c.complete = nil
	c.fullReport = nil
	c.dash.AuditMissing, c.dash.AuditDifferent = 0, 0
	c.failedFile = ""
	c.paused = false
	if trigger == "start" || trigger == "newmedia" {
		c.suppressCharge = false
	}
	if trigger != "newmedia" && trigger != "check" {
		c.extraAttempts = 0
	}
	if trigger != "configure" && trigger != "check" {
		c.dash.totals = totals{Size: c.dash.Size}
		c.dash.Rate = 0
		c.dash.ETA = 0
	}
	bounded, cancel := context.WithTimeout(parent, 4*time.Hour)
	ctx, interrupt := context.WithCancelCause(bounded)
	c.interrupt = interrupt
	c.cancel = cancel
	c.resume = false
	c.current = progress{phase: "connecting"}
	if trigger == "discard" {
		c.current.phase = "stopping"
	}
	c.controlKey = id()
	c.trigger = trigger
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer cancel()
		err := countdown(ctx, seconds, time.Second, c.update)
		if err == nil {
			if seconds > 0 {
				c.update(archive.Progress{Phase: "connecting"})
			}
			if c.work != nil {
				err = c.work(ctx, c.update)
			} else {
				target := cfg
				if trigger == "configure" {
					target.Networks = nil
					target.rememberPrimary()
				}
				err = backup(ctx, target, c.dir, c.lab, trigger, keys, c.update)
			}
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		phase := outcome(err)
		if trigger == "newmedia" {
			c.extraAttempts++
			if err == nil {
				c.extraAttempts = 0
			}
		}
		if trigger == "check" && c.pausedJob() && err == nil {
			phase = "paused"
		}
		if trigger == "discard" {
			if err == nil {
				phase = "cancelled"
			} else {
				phase = "cleanup_failed"
			}
		}
		if c.paused && (err == context.Canceled || errors.Is(err, archive.ErrPaused)) {
			phase = "paused"
		}
		if trigger == "configure" || trigger == "check" {
			if err == nil && trigger == "configure" {
				if save(filepath.Join(c.dir, "settings.json"), cfg) != nil {
					phase = "save_failed"
				} else {
					if cfg.Revision != c.cfg.Revision {
						c.index = nil
						c.catalog = nil
						c.issues = nil
						c.dash = c.probe
					} else {
						c.dash.Free, c.dash.LastCheck = c.probe.Free, c.probe.LastCheck
					}
					c.cfg = cfg
					c.resume = false
					phase = "configured"
				}
			} else if err == nil && phase != "paused" {
				phase = "checked"
			}
		} else {
			if parent.Err() != nil {
				phase = "interrupted"
			}
			if trigger == "discard" {
				c.dash.Size = 0
			}
			c.last.Index = c.current.index
			c.last.Count = c.current.count
			c.last.Pending = phase == "interrupted" || phase == "restore_failed"
			c.last.Phase = phase
			c.last.At = time.Now().Unix()
			if c.finishRecord(phase) != nil {
				phase = "save_failed"
			}
		}
		if trigger == "discard" && c.pausedJob() {
			phase = "cleanup_failed"
		}
		if cfg.Notice != "" && !c.lab && trigger != "configure" && trigger != "check" && trigger != "discard" && parent.Err() == nil {
			c.sendNotice(parent, cfg.Settings, phase, c.last.Verified, c.last.Count)
		}
		c.controlKey = id()
		c.current.phase = phase
		if trigger != "configure" && trigger != "check" && trigger != "discard" && !auditing(trigger) && parent.Err() == nil {
			if phase == "verified" && cfg.After == "off" && len(keys) == 0 && !c.lab {
				c.powerAt = time.Now().Add(30 * time.Second)
			} else if phase == "verified" && cfg.After == "awake" && !c.lab {
				c.holdAwake(parent, cfg.Settings)
			}
			if trigger != "newmedia" && trigger != "charge" && cfg.Retry && retryable(phase) && !c.last.Cancel && c.retries < 3 && !c.lab {
				c.retryAt = time.Now().Add(time.Minute)
			}
		}
		if phase == "verified" {
			c.current.percent = 100
		}
		c.cancel = nil
	}()
	return true
}

func (c *controller) handle(parent context.Context, cmd string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cmd == "health" {
		return c.health()
	}
	if c.inhibited() && cmd != "status" {
		return "busy\n"
	}
	if strings.HasPrefix(cmd, "ssh ") {
		return c.sshCommand(parent, cmd)
	}
	if strings.HasPrefix(cmd, "tools ") {
		return c.toolsCommand(parent, cmd)
	}
	if strings.HasPrefix(cmd, "wifi ") {
		return c.wifiCommand(parent, cmd)
	}
	return c.command(parent, cmd)
}
func (c *controller) command(parent context.Context, cmd string) string {
	switch cmd {
	case "playback":
		return c.playback()
	case "details":
		return c.summary()
	case "start", "demo", "check", "audit", "auditall", "auditcard":
		if c.lab != (cmd == "demo") && cmd != "check" {
			return "error\n"
		}
		if c.pair != nil && c.current.phase != "pairing" && !c.showingQR {
			c.remoteStart(parent, cmd)
		} else {
			c.begin(parent, cmd, 0, nil)
		}
	case "discard":
		if c.cancel == nil && c.pausedJob() {
			c.begin(parent, "discard", 0, nil)
		}
	case "pause", "cancel":
		c.controlKey = id()
		c.powerAt = time.Time{}
		c.retryAt = time.Time{}
		if cmd == "cancel" && c.cancel == nil && c.pausedJob() {
			c.begin(parent, "discard", 0, nil)
			break
		}
		if c.cancel != nil {
			if c.trigger == "discard" {
				break
			}
			if cmd == "pause" && c.current.phase != "upload" && c.current.phase != "verify" && c.current.phase != "recheck" && c.current.phase != "scan" {
				break
			}
			c.paused = cmd == "pause"
			if c.trigger != "configure" && c.trigger != "check" {
				c.last.Cancel = true
				c.suppressCharge = true
				if c.writeState() != nil {
					c.current.phase = "save_failed"
				}
			}
			c.current.phase = "stopping"
			if c.paused {
				c.interrupt(archive.ErrPaused)
			} else {
				c.interrupt(archive.ErrDiscard)
			}
		}
	case "shutdown":
		if c.cfg.Shutdown && c.cfg.inWindow(time.Now()) && !c.pausedJob() && !c.lab && c.pair == nil && externalPower() && time.Since(c.shutdownAt) > time.Minute {
			c.shutdownAt = time.Now()
			c.begin(parent, "shutdown", 5, nil)
		}
	case "pair":
		if c.cancel == nil && c.pair != nil {
			c.showingQR = true
		}
		if c.cancel == nil && c.pair == nil && !c.lab && !c.wifiBusy() && !c.lanBusy {
			c.openPair(parent)
		}
	case "unpair":
		if c.pair != nil {
			c.pair.stop()
		}
	case "status":
	default:
		return "error\n"
	}
	p := c.current
	if c.showingQR && c.pair != nil {
		p = progress{phase: "pairing"}
	}
	if !c.powerAt.IsZero() {
		p = progress{phase: "powerdown", percent: max(0, min(30, int(time.Until(c.powerAt).Seconds())+1))}
	}
	return fmt.Sprintf("v1 %s %d %d %d %t\n", p.phase, p.percent, p.index, p.count, c.lab)
}

type chargeCycle struct {
	plugged    bool
	since      time.Time
	due        time.Time
	attempts   int
	suppressed bool
}

func (a *chargeCycle) tick(now time.Time, powered, enabled, busy bool, phase string) bool {
	if !powered {
		*a = chargeCycle{}
		return false
	}
	if !a.plugged {
		a.plugged = true
		a.since = now
		a.due = now.Add(15 * time.Second)
	}
	if busy || !enabled || a.suppressed {
		return false
	}
	if a.attempts > 0 && !retryable(phase) {
		a.suppressed = true
		return false
	}
	if a.attempts >= 3 || now.Before(a.due) {
		return false
	}
	a.attempts++
	a.due = now.Add(time.Minute)
	return true
}
func externalPower() bool {
	role := read("/sys/class/typec/port0/power_role")
	return strings.Contains(role, "[sink]") || role == "sink"
}

func (c *controller) schedule(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	cycle := chargeCycle{suppressed: c.inPlace}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			powered := externalPower()
			c.mu.Lock()
			if c.inhibited() {
				c.mu.Unlock()
				continue
			}
			c.policyTick(ctx, now, powered)
			if !powered && !c.pausedJob() {
				c.extraAttempts = 0
				c.suppressCharge = false
			}
			if c.resume && !c.lanBusy && c.cfg.inWindow(now) && powered && c.cancel == nil && c.pair == nil && !c.wifiBusy() {
				c.resume = false
				cycle.suppressed = true
				c.begin(ctx, "resume", 5, nil)
			} else if cycle.tick(now, powered, c.cfg.inWindow(now) && c.cfg.Charging && !c.suppressCharge && c.extraAttempts == 0, c.cancel != nil || c.lanBusy || c.pair != nil || c.wifiBusy() || !c.powerAt.IsZero() || !c.retryAt.IsZero(), c.current.phase) {
				c.begin(ctx, "charge", 5, nil)
			}
			// Supplemental scans must not race the first plug-in run or pending resume.
			c.chargeReady = powered && (cycle.attempts > 0 || cycle.suppressed)
			c.mu.Unlock()
		}
	}
}
