package main

import (
	"camera-backup/archive"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type request struct {
	Client, Expected                string
	Seconds                         int
	Action, Path, SSID, Key, Op, ID string
	Keys                            []string
	Settings                        Settings
}
type netInfo struct {
	SSID          string
	Auto, Trusted bool
}
type live struct {
	SettingsKey                                     string
	ControlKey, ClipID, ReportID                    string
	Clip                                            string
	Signal                                          int
	Busy                                            bool
	Storage                                         []mediaSpace
	Trigger                                         string
	ReportReady                                     bool
	Version                                         string
	ReleaseID, ReleaseCode                          string
	Phase, File, IP, SSID                           string
	Battery, Temp, Percent, Index, Count, Remaining int
	Dashboard                                       dashboard
	Networks                                        []netInfo
	Diagnostic                                      diagnostic
	Powered                                         bool
}

func (c *controller) live(ctx context.Context) live { return c.liveFor(ctx, "") }
func (c *controller) liveFor(ctx context.Context, client string) live {
	d := c.dash
	if time.Since(c.meter.sampled) > 3*time.Second {
		d.Rate = 0
		d.ETA = 0
	}
	temp, _ := strconv.Atoi(read("/sys/class/power_supply/battery/temp"))
	version, _ := os.Readlink(c.dir + "/current")
	v := live{Version: filepath.Base(version), Phase: c.current.phase, File: c.failedFile, Battery: battery(), Temp: temp, Percent: c.current.percent, Index: c.current.index, Count: c.current.count, Dashboard: d, IP: c.wifi.ip, SSID: c.wifi.current.name, Powered: externalPower(), Diagnostic: c.report}
	v.Trigger = c.displayTrigger()
	if c.controlKey == "" {
		c.controlKey = id()
	}
	v.ControlKey = c.controlKey
	v.SettingsKey = c.settingsKey
	v.ReportID = c.reportID
	v.Clip = c.clipStatus
	if client != "" && c.clipOwner == client {
		v.ClipID = c.clipID
	} else if c.clipStop != nil {
		v.Clip = "other"
	} else {
		v.Clip = ""
	}
	v.Signal = c.wifi.current.db
	v.Busy = c.lanBusy || c.wifiBusy()
	v.Storage = mediaStorage()
	v.ReportReady = len(c.fullReport) > 0
	if v.Phase == "pairing" && c.pausedJob() {
		v.Phase = "paused"
	}
	if !c.powerAt.IsZero() {
		v.Phase = "powerdown"
		v.Percent = max(0, min(30, int(time.Until(c.powerAt).Seconds())+1))
	}
	if client != "" && c.ticket.owner == client && c.ticket.pair != nil && c.ticket.pair == c.pair && time.Now().Before(c.ticket.expires) {
		v.ReleaseID = c.ticket.file.ID
		v.ReleaseCode = c.ticket.code
	}
	if end, ok := ctx.Deadline(); ok {
		v.Remaining = max(0, int(time.Until(end).Seconds()))
	}
	for _, n := range c.cfg.Networks {
		v.Networks = append(v.Networks, netInfo{n.SSID, n.Auto, n.Trusted})
	}
	return v
}
func (c *controller) manage(ctx, parent context.Context, p *pairSession, w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != p.url || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		w.WriteHeader(403)
		return
	}
	var q request
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		w.WriteHeader(400)
		return
	}
	c.mu.Lock()
	if c.pair != p || ctx.Err() != nil || c.lab {
		c.mu.Unlock()
		w.WriteHeader(403)
		return
	}
	if len(q.Client) > 64 {
		c.mu.Unlock()
		w.WriteHeader(400)
		return
	}
	switch q.Action {
	case "start", "pause", "cancel", "selected", "audit", "auditcard", "auditall", "check", "record", "prepare_release", "release":
		if q.Expected == "" || q.Expected != c.controlKey {
			c.mu.Unlock()
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
	}
	if q.Action == "camera" {
		if c.lanBusy || c.cancel != nil || c.wifiBusy() {
			c.mu.Unlock()
			w.WriteHeader(409)
			return
		}
		c.lanBusy = true
		c.mu.Unlock()
		data, e := observeCamera(ctx)
		c.mu.Lock()
		c.lanBusy = false
		c.mu.Unlock()
		if e != nil {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(data)
		return
	}
	if q.Action == "thumbnail" {
		if c.cancel != nil || c.lanBusy || c.wifiBusy() {
			c.mu.Unlock()
			w.WriteHeader(409)
			return
		}
		var entry archive.Entry
		for _, item := range c.catalog {
			if item.ID == q.ID {
				entry = item
				break
			}
		}
		c.lanBusy = true
		c.mu.Unlock()
		defer func() { c.mu.Lock(); c.lanBusy = false; c.mu.Unlock() }()
		if entry.ID == "" || readiness(false) != nil {
			w.WriteHeader(409)
			return
		}
		data, e := thumbnail(ctx, entry)
		if e != nil {
			w.WriteHeader(422)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(data)
		return
	}
	if q.Action == "live" || q.Action == "details" || q.Action == "browse" || q.Action == "shares" || q.Action == "discover" || q.Action == "prepare_release" || q.Action == "release" || q.Action == "record" {
		parent = ctx
	}
	result, ok := c.perform(parent, q)
	if ok && result == nil && c.lanBusy && q.Action != "record" {
		result = map[string]string{"ReportID": c.reportID}
	}
	c.mu.Unlock()
	if !ok {
		w.WriteHeader(409)
		return
	}
	if result == nil {
		result = true
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
func (c *controller) perform(ctx context.Context, q request) (any, bool) {
	switch q.Action {
	case "record":
		return nil, c.record(ctx, q.Seconds, q.Client)
	case "stopRecord":
		if c.clipStop != nil && q.Client != "" && q.Client == c.clipOwner && q.ID != "" && q.ID == c.clipID {
			c.clipStop()
			return true, true
		}
		return nil, false
	case "live":
		c.refreshWifi(ctx)
		return c.liveFor(ctx, q.Client), true
	case "report":
		return append([]archive.Entry{}, c.fullReport...), true
	case "files":
		return append([]archive.Entry{}, c.catalog...), true
	case "pause", "cancel":
		if q.Action == "pause" {
			switch c.current.phase {
			case "scan", "upload", "verify", "recheck":
			default:
				return nil, false
			}
		}
		if c.current.phase == "stopping" || c.current.phase == "restoring" {
			return nil, false
		}
		if c.cancel == nil && !c.pausedJob() && c.powerAt.IsZero() {
			return nil, false
		}
		if c.cancel == nil && c.pausedJob() && q.Action == "cancel" {
			return nil, c.remoteStart(ctx, "discard")
		}
		return c.command(ctx, q.Action), true
	}
	if c.cancel != nil || c.lanBusy || c.wifiBusy() {
		return nil, false
	}
	switch q.Action {
	case "start", "selected", "audit", "auditall", "auditcard", "check":
		if q.Action == "selected" {
			if len(q.Keys) == 0 || len(q.Keys) > 512 {
				return nil, false
			}
			ids := map[string]bool{}
			for _, r := range c.catalog {
				ids[r.ID] = true
			}
			for _, k := range q.Keys {
				if !ids[k] {
					return nil, false
				}
				delete(ids, k)
			}
			c.selection = append([]string(nil), q.Keys...)
		}
		return nil, c.remoteStart(ctx, q.Action)
	case "prepare_release":
		return nil, c.prepareRelease(ctx, q.ID, q.Client)
	case "release":
		return nil, c.releaseOne(ctx, q)
	case "details":
		for _, r := range c.catalog {
			if r.ID == q.ID {
				c.background(ctx, func(ctx context.Context) (diagnostic, error) {
					b, e := exec.CommandContext(ctx, "/usr/bin/ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height,duration,r_frame_rate", "-of", "json", r.Source).Output()
					var v struct {
						Streams []struct {
							Width, Height int
							Duration      string
							Rate          string `json:"r_frame_rate"`
						}
					}
					if e != nil || json.Unmarshal(b, &v) != nil || len(v.Streams) == 0 {
						return diagnostic{}, errStorage
					}
					x := v.Streams[0]
					return diagnostic{Message: fmt.Sprintf("%d × %d · %s s · %s fps", x.Width, x.Height, x.Duration, x.Rate)}, nil
				})
				return nil, true
			}
		}
	case "wifi":
		if c.pausedJob() {
			return nil, false
		}
		switch q.Op {
		case "auto", "manual", "allow", "deny", "forget", "first":
		default:
			return nil, false
		}
		next, e := modify(c.cfg, q.Op, q.SSID, "")
		if e != nil || save(c.dir+"/settings.json", next) != nil {
			return nil, false
		}
		if c.cfg.Settings != next.Settings {
			c.settingsKey = id()
		}
		c.controlKey = id()
		c.ticket = ticket{}
		c.cfg = next
		return nil, true
	case "join", "ap":
		if q.Action == "join" && !validSSID(q.SSID) {
			return nil, false
		}
		cmd := "wifi " + q.Action
		if q.Action == "join" {
			cmd += " " + hex.EncodeToString([]byte(q.SSID)) + " " + hex.EncodeToString([]byte(q.Key))
		}
		pair := c.pair
		c.pair = nil
		result := c.wifiCommand(ctx, cmd)
		if result == "error\n" || c.wifi.active == nil {
			c.pair = pair
			return nil, false
		}
		if pair != nil {
			pair.stop()
		}
		if c.current.phase == "pairing" {
			c.current = progress{phase: "idle"}
		}
		return nil, true
	case "speed", "browse", "shares", "discover":
		cfg := c.cfg.clone()
		if q.Action == "browse" || q.Action == "shares" {
			if q.Settings.Protocol != "" || q.Settings.Host == "" && cfg.Protocol != "" {
				return nil, false
			}
			if q.Settings.Host != "" {
				s := q.Settings
				if q.Action == "shares" && s.Share == "" {
					s.Share = "temporary"
				}
				if s.Path == "" {
					s.Path = "temporary"
				}
				merged, e := merge(cfg.Settings, s)
				if e != nil {
					return nil, false
				}
				cfg.Settings = merged
			}
			if q.Path != "" {
				for _, part := range strings.Split(q.Path, "/") {
					if !validPart(part) {
						return nil, false
					}
				}
			}
		}
		c.background(ctx, func(ctx context.Context) (diagnostic, error) { return diagnose(ctx, cfg, q) })
		return nil, true
	}
	return nil, false
}
func (c *controller) remoteStart(ctx context.Context, action string) bool {
	c.remote = true
	defer func() { c.remote = false }()
	return c.begin(ctx, action, 0, nil)
}
func (c *controller) background(ctx context.Context, f func(context.Context) (diagnostic, error)) {
	c.lanBusy = true
	c.reportID = id()
	c.report = diagnostic{Message: "working"}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		ctx, stop := context.WithTimeout(ctx, 25*time.Second)
		defer stop()
		var d diagnostic
		e := readiness(false)
		if e == nil {
			d, e = f(ctx)
		}
		if e != nil {
			d = diagnostic{Message: outcome(e)}
		}
		c.mu.Lock()
		c.report = d
		c.lanBusy = false
		c.mu.Unlock()
	}()
}
func diagnose(ctx context.Context, cfg profile, q request) (diagnostic, error) {
	if q.Action == "discover" {
		return discover(ctx)
	}
	s := cfg.Settings
	if s.validate() != nil {
		return diagnostic{}, errConfig
	}
	a, ip, mode := actual(ctx)
	if mode != "sta" || ip == "-" || cfg.denied(a.name) || !(cfg.allowed(a.name) || q.Settings.Password != "" && a.name == s.SSID) {
		return diagnostic{}, errNetwork
	}
	addr := net.JoinHostPort(s.Host, "445")
	if q.Action == "speed" {
		var speed float64
		err := s.connect(ctx, func(t archive.Target) error {
			start := time.Now()
			if e := probeBytes(t, s.base(), 2<<20); e != nil {
				return e
			}
			speed = 4.194304 / time.Since(start).Seconds()
			return nil
		})
		return diagnostic{Message: "speed", Mbps: speed}, err
	}
	if q.Action == "shares" {
		s.Share = ""
	}
	names, e := archive.Browse(ctx, addr, s.User, s.Password, s.Share, q.Path)
	d := diagnostic{Message: q.Action}
	for _, name := range names {
		if validPart(name) && !strings.HasSuffix(name, "$") {
			d.Names = append(d.Names, name)
		}
		if len(d.Names) == 512 {
			break
		}
	}
	sort.Strings(d.Names)
	return d, e
}
