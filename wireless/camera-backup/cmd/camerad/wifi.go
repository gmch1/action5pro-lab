package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/pbkdf2"
)

type savedNetwork struct {
	SSID, Key     string
	Auto, Trusted bool
}
type accessPoint struct {
	name      string
	freq, db  int
	protected bool
}
type wireless struct {
	points            []accessPoint
	current           accessPoint
	ip, mode, message string
	active            context.CancelFunc
	last, visible     time.Time
	checking          bool
}

func validSSID(s string) bool {
	return len(s) > 0 && len(s) <= 32 && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}

var escapedByte = regexp.MustCompile(`\\x([a-fA-F0-9]{2})`)

func decodeSSID(s string) string {
	return escapedByte.ReplaceAllStringFunc(s, func(v string) string { b, _ := hex.DecodeString(v[2:]); return string(b) })
}
func parseAP(raw string) accessPoint {
	var a accessPoint
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "SSID: "):
			a.name = decodeSSID(strings.TrimPrefix(line, "SSID: "))
		case strings.HasPrefix(line, "freq: "):
			fmt.Sscanf(line, "freq: %d", &a.freq)
		case strings.HasPrefix(line, "signal: "):
			var v float64
			fmt.Sscanf(line, "signal: %f", &v)
			a.db = int(v)
		case strings.Contains(line, "Authentication suites:") && strings.Contains(line, "PSK"):
			a.protected = true
		}
	}
	return a
}
func scanList(raw string) []accessPoint {
	best := map[string]accessPoint{}
	for _, block := range strings.Split("\n"+raw, "\nBSS ")[1:] {
		a := parseAP(block)
		if !validSSID(a.name) || a.freq < 2000 || a.freq > 7200 || a.db >= 0 || a.db < -120 {
			continue
		}
		if prior, ok := best[a.name]; !ok || a.protected && !prior.protected || a.protected == prior.protected && a.db > prior.db {
			best[a.name] = a
		}
	}
	list := make([]accessPoint, 0, len(best))
	for _, a := range best {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].db == list[j].db {
			return list[i].name < list[j].name
		}
		return list[i].db > list[j].db
	})
	return list
}

func iw(ctx context.Context, op string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	raw, e := exec.CommandContext(ctx, "/usr/sbin/iw", "dev", "wlan0", op).Output()
	return string(raw), e
}
func actual(ctx context.Context) (accessPoint, string, string) {
	raw, _ := iw(ctx, "link")
	a := parseAP(raw)
	if !validSSID(a.name) {
		a.name = ""
	}
	mode := "off"
	if a.name != "" {
		mode = "sta"
	} else if s, _ := iw(ctx, "info"); strings.Contains(s, "type AP\n") {
		mode = "ap"
	}
	ip := "-"
	if v := privateIP(); v != nil {
		ip = v.String()
	}
	return a, ip, mode
}
func (p profile) lookup(ssid string) int {
	for i, n := range p.Networks {
		if n.SSID == ssid {
			return i
		}
	}
	return -1
}
func (p *profile) rememberPrimary() {
	if p.SSID == "" {
		return
	}
	i := p.lookup(p.SSID)
	if i < 0 {
		p.Networks = append(p.Networks, savedNetwork{SSID: p.SSID, Key: p.WiFiKey, Trusted: true})
	} else {
		if p.WiFiKey != "" {
			p.Networks[i].Key = p.WiFiKey
		}
		p.Networks[i].Trusted = true
	}
}
func (p profile) clone() profile { p.Networks = append([]savedNetwork(nil), p.Networks...); return p }

// Existing backup permissions are changed only by the network controls.
// A form save must not silently undo an explicit denial.
func (p profile) denied(ssid string) bool {
	i := p.lookup(ssid)
	return i >= 0 && !p.Networks[i].Trusted
}
func (p profile) allowed(ssid string) bool {
	if i := p.lookup(ssid); i >= 0 {
		return p.Networks[i].Trusted
	}
	return ssid != "" && ssid == p.SSID
}
func (p profile) choose(ctx context.Context) (Settings, error) {
	s := p.Settings
	if p.validate() != nil {
		return Settings{}, errConfig
	}
	a, ip, mode := actual(ctx)
	if mode == "sta" {
		if !p.allowed(a.name) || ip == "-" || s.Band == "5" && a.freq < 4900 {
			return s, errNetwork
		}
		s.SSID = a.name
		// Never try a different network's key if the link drops between checks.
		s.Switch = false
		s.WiFiKey = ""
		return s, nil
	}
	if !s.Switch || mode != "ap" {
		return s, errNetwork
	}
	if !p.allowed(s.SSID) {
		return s, errNetwork
	}
	if len(p.Networks) > 1 {
		if raw, e := iw(ctx, "scan"); e == nil {
			for _, ap := range p.ranked(raw) {
				if i := p.lookup(ap.name); i >= 0 {
					n := p.Networks[i]
					if n.Trusted && n.Key != "" && (n.Auto || n.SSID == s.SSID) && ap.protected {
						if s.SSID != n.SSID {
							s.Address, s.Gateway, s.DNS = "", "", ""
						}
						s.SSID, s.WiFiKey = n.SSID, n.Key
						break
					}
				}
			}
		}
	}
	return s, nil
}
func (c *controller) wifiBusy() bool { return c.wifi.active != nil }
func (c *controller) wifiSnapshot() string {
	w := &c.wifi
	var out strings.Builder
	mode, msg, ip := w.mode, w.message, w.ip
	if mode == "" {
		mode = "off"
	}
	if msg == "" {
		msg = "idle"
	}
	if ip == "" {
		ip = "-"
	}
	fmt.Fprintf(&out, "W1 %s %s %s\n", mode, ip, msg)
	seen := make(map[string]bool)
	emit := func(a accessPoint, visible bool) {
		if a.name == "" || seen[a.name] || len(seen) >= 64 {
			return
		}
		seen[a.name] = true
		flags := 0
		if visible {
			flags |= 1
		}
		if a.name == w.current.name {
			flags |= 2
			a.freq = w.current.freq
			a.db = w.current.db
		}
		if a.protected {
			flags |= 4
		}
		if i := c.cfg.lookup(a.name); i >= 0 {
			n := c.cfg.Networks[i]
			flags |= 8
			if n.Auto {
				flags |= 16
			}
			if n.Trusted {
				flags |= 32
			}
			if n.Key != "" {
				flags |= 64
			}
		}
		fmt.Fprintf(&out, "%x %d %d %d\n", a.name, a.freq, a.db, flags)
	}
	byName := map[string]accessPoint{}
	for _, a := range w.points {
		byName[a.name] = a
	}
	if a, ok := byName[w.current.name]; ok {
		emit(a, true)
	} else {
		emit(w.current, true)
	}
	for _, n := range c.cfg.Networks {
		if a, ok := byName[n.SSID]; ok {
			emit(a, true)
		} else {
			emit(accessPoint{name: n.SSID}, false)
		}
	}
	for _, a := range w.points {
		emit(a, true)
	}
	out.WriteString(".\n")
	return out.String()
}

// Caller holds c.mu. Receipt files are already destination-specific. Keep
// in-memory counts, reports and confirmations scoped to the same destination.
func (c *controller) observeWifi(a accessPoint, ip, mode string) {
	w := &c.wifi
	if c.cfg.routeToMirror(w.current.name) != c.cfg.routeToMirror(a.name) {
		c.dash.Scanned = false
		c.dash.AuditMissing, c.dash.AuditDifferent = 0, 0
		c.dash.Free, c.dash.LastCheck = -1, 0
		c.index, c.catalog, c.issues, c.fullReport = nil, nil, nil, nil
		c.ticket = ticket{}
		c.controlKey = id()
		c.powerAt = time.Time{}
		select {
		case c.rescan <- struct{}{}:
		default:
		}
		if c.cancel == nil {
			switch c.current.phase {
			case "empty", "previous", "verified", "checked", "mismatch":
				c.current = progress{phase: "idle"}
			}
		}
	}
	w.current, w.ip, w.mode = a, ip, mode
	w.last = time.Now()
}

func (c *controller) refreshWifi(ctx context.Context) {
	w := &c.wifi
	w.visible = time.Now()
	if w.active != nil || w.checking || time.Since(w.last) < 2*time.Second || ctx.Err() != nil {
		return
	}
	w.checking = true
	before := w.last
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		a, ip, mode := actual(ctx)
		c.mu.Lock()
		defer c.mu.Unlock()
		if w.active == nil && w.last == before && ctx.Err() == nil {
			c.observeWifi(a, ip, mode)
		}
		w.checking = false
	}()
}

func modify(p profile, op, ssid, key string) (profile, error) {
	if !validSSID(ssid) {
		return p, errConfig
	}
	p = p.clone()
	i := p.lookup(ssid)
	if i < 0 && op != "join" {
		return p, errConfig
	}
	switch op {
	case "join":
		if i < 0 {
			if len(p.Networks) >= 16 {
				return p, errConfig
			}
			p.Networks = append(p.Networks, savedNetwork{SSID: ssid})
			i = len(p.Networks) - 1
		}
		if key != "" {
			if len(key) < 8 || len(key) > 63 || strings.IndexFunc(key, unicode.IsControl) >= 0 {
				return p, errConfig
			}
			p.Networks[i].Key = hex.EncodeToString(pbkdf2.Key([]byte(key), []byte(ssid), 4096, 32, sha1.New))
			if p.SSID == ssid {
				p.WiFiKey = p.Networks[i].Key
			}
		}
		if p.Networks[i].Key == "" {
			return p, errConfig
		}
	case "first":
		n := p.Networks[i]
		copy(p.Networks[1:i+1], p.Networks[:i])
		p.Networks[0] = n
	case "forget":
		p.Networks = append(p.Networks[:i], p.Networks[i+1:]...)
		if p.SSID == ssid {
			p.Address, p.Gateway, p.DNS = "", "", ""
			p.SSID = ""
			p.WiFiKey = ""
			p.Switch = false
			for _, n := range p.Networks {
				if n.Trusted && n.Key != "" && n.SSID != p.MirrorSSID {
					p.SSID = n.SSID
					p.WiFiKey = n.Key
					p.Switch = true
					break
				}
			}
		}
	case "auto", "manual":
		if p.Networks[i].Key == "" {
			return p, errConfig
		}
		p.Networks[i].Auto = op == "auto"
	case "allow", "deny":
		n := &p.Networks[i]
		n.Trusted = op == "allow"
		if n.Trusted && n.Key != "" && n.SSID != p.MirrorSSID {
			if p.SSID != ssid {
				p.Address, p.Gateway, p.DNS = "", "", ""
			}
			p.SSID = ssid
			p.WiFiKey = n.Key
			p.Switch = true
		}
		if !n.Trusted && p.SSID == ssid {
			p.Switch = false
			p.WiFiKey = ""
		}
	default:
		return p, errConfig
	}
	return p, nil
}

func (c *controller) wifiCommand(ctx context.Context, line string) string {
	fields := strings.Fields(line)
	if c.inhibited() || c.lab || len(fields) < 2 || len(fields) > 4 || ctx.Err() != nil {
		return "error\n"
	}
	op := fields[1]
	w := &c.wifi
	if op == "status" {
		c.refreshWifi(ctx)
		return c.wifiSnapshot()
	}
	if op == "cancel" {
		if w.active != nil {
			w.active()
		}
		return c.wifiSnapshot()
	}
	if c.lanBusy || c.cancel != nil || c.pair != nil || w.active != nil {
		if w.active == nil {
			w.message = "busy"
		}
		return c.wifiSnapshot()
	}
	var ssid, key string
	if len(fields) > 2 {
		name, e := hex.DecodeString(fields[2])
		if e != nil || !validSSID(string(name)) {
			return "error\n"
		}
		ssid = string(name)
	}
	if len(fields) > 3 {
		raw, e := hex.DecodeString(fields[3])
		if e != nil || !utf8.Valid(raw) {
			return "error\n"
		}
		key = string(raw)
	}
	next := c.cfg
	if op != "scan" && op != "ap" {
		var e error
		next, e = modify(c.cfg, op, ssid, key)
		if e != nil {
			w.message = "invalid"
			return c.wifiSnapshot()
		}
	}
	w.message = "working"
	if op == "scan" {
		w.message = "scanning"
	}
	job, cancel := context.WithTimeout(ctx, 75*time.Second)
	w.active = cancel
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer cancel()
		var list []accessPoint
		msg := "saved"
		var err error
		switch op {
		case "scan":
			if !deviceReady(false) {
				msg = "busy"
				err = errUnsafe
				break
			}
			var raw string
			var b []byte
			b, err = exec.CommandContext(job, "/usr/bin/python3", "-I", "-B", runtimeDir+"/network.py", "scan").Output()
			raw = string(b)
			if err != nil {
				_ = recoverNetwork()
			}
			list = scanList(raw)
			msg = "idle"
			if err != nil {
				msg = "scanerror"
			}
		case "join", "ap":
			msg, err = manualLink(job, op, next, ssid, key != "")
		}
		a, ip, mode := actual(ctx)
		c.mu.Lock()
		defer c.mu.Unlock()
		if err == nil && op != "scan" && op != "ap" {
			if next.Revision == "" {
				next.Revision = id()
			}
			if save(filepath.Join(c.dir, "settings.json"), next) != nil {
				msg = "saveerror"
			} else {
				c.cfg = next
				c.resume = false
			}
		}
		if op == "scan" && err == nil {
			w.points = list
		}
		c.observeWifi(a, ip, mode)
		w.message = msg
		w.active = nil
	}()
	return c.wifiSnapshot()
}

func manualLink(ctx context.Context, op string, p profile, ssid string, rekey bool) (string, error) {
	if !deviceReady(false) {
		return "busy", errUnsafe
	}
	a, ip, mode := actual(ctx)
	if op == "join" && a.name == ssid && ip != "-" && !rekey {
		return "connected", nil
	}
	if mode == "sta" || mode == "off" || op == "ap" {
		if transition(ctx, "ap", Settings{}) != nil {
			return "busy", errNetwork
		}
		if op == "ap" {
			return "hotspot", nil
		}
	}
	i := p.lookup(ssid)
	if i < 0 {
		return "invalid", errConfig
	}
	n := p.Networks[i]
	cfg := Settings{SSID: n.SSID, WiFiKey: n.Key, Band: p.Band}
	if p.SSID == ssid {
		cfg.Address, cfg.Gateway, cfg.DNS = p.Address, p.Gateway, p.DNS
	}
	e := transition(ctx, "manual", cfg)
	if e == nil && onNetwork(ctx, ssid) && privateIP() != nil && ctx.Err() == nil {
		return "connected", nil
	}
	if r := restoreManual(); r != nil {
		return "restoreerror", r
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return "cancelled", ctx.Err()
	}
	return "joinerror", errNetwork
}

func restoreManual() error {
	return transition(context.Background(), "recover", Settings{})
}

func (c *controller) autoJoin(ctx context.Context) {
	// A single boot-time attempt. An explicit disconnect must never be undone.
	select {
	case <-ctx.Done():
		return
	case <-time.After(25 * time.Second):
	}
	c.mu.Lock()
	enabled := false
	for _, n := range c.cfg.Networks {
		enabled = enabled || n.Auto
	}
	if c.inhibited() || !enabled || c.cancel != nil || c.pair != nil || c.wifiBusy() || !c.wifi.visible.IsZero() {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	if _, _, mode := actual(ctx); mode != "ap" {
		return
	}
	raw, e := iw(ctx, "scan")
	if e != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.wifi.visible.IsZero() || c.cancel != nil || c.wifiBusy() || c.pair != nil {
		return
	}
	for _, ap := range c.cfg.ranked(raw) {
		if i := c.cfg.lookup(ap.name); i >= 0 && c.cfg.Networks[i].Auto && ap.protected {
			c.wifiCommand(ctx, fmt.Sprintf("wifi join %x", ap.name))
			return
		}
	}
}

func (p profile) ranked(raw string) []accessPoint {
	aps := scanList(raw)
	if p.Band == "5" {
		list := aps[:0]
		for _, ap := range aps {
			if ap.freq >= 4900 {
				list = append(list, ap)
			}
		}
		aps = list
	}
	sort.SliceStable(aps, func(i, j int) bool {
		if p.Band == "prefer" && (aps[i].freq >= 4900) != (aps[j].freq >= 4900) {
			return aps[i].freq >= 4900
		}
		return p.lookup(aps[i].name) < p.lookup(aps[j].name)
	})
	return aps
}
