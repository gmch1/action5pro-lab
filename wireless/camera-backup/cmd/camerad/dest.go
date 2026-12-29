package main

import (
	"bytes"
	"camera-backup/archive"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

func validRoot(s, protocol string) bool {
	if protocol == "" {
		return validPart(s)
	}
	if s == "/" {
		return true
	}
	if len(s) > 256 {
		return false
	}
	for _, v := range strings.Split(strings.TrimPrefix(s, "/"), "/") {
		if !validPart(v) {
			return false
		}
	}
	return true
}
func (s Settings) advanced() error {
	if s.Address != "" {
		a, e := netip.ParsePrefix(s.Address)
		if e != nil || !a.Addr().Is4() || !a.Addr().IsPrivate() || a.Bits() < 8 || a.Bits() > 30 || a.Masked().Addr() == a.Addr() {
			return errConfig
		}
		if s.Gateway != "" {
			ip, e := netip.ParseAddr(s.Gateway)
			if e != nil || !a.Contains(ip) || ip == a.Addr() {
				return errConfig
			}
		}
		if s.DNS != "" {
			ip, e := netip.ParseAddr(s.DNS)
			if e != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
				return errConfig
			}
		}
	} else if s.Gateway != "" || s.DNS != "" {
		return errConfig
	}
	if s.Port < 0 || s.Port > 65535 {
		return errConfig
	}
	switch s.Protocol {
	case "":
		if s.Port != 0 {
			return errConfig
		}
	case "sftp":
		if !strings.HasPrefix(s.Pin, "SHA256:") || len(s.Pin) != 50 {
			return errConfig
		}
	case "dav":
	case "nfs":
		if s.Password != "" || s.Port != 0 {
			return errConfig
		}
		if _, _, ok := s.unixIDs(); !ok {
			return errConfig
		}
	default:
		return errConfig
	}
	for _, v := range []string{s.Device, s.Project} {
		if v != "" && !validPart(v) {
			return errConfig
		}
	}
	if s.MirrorHost != "" {
		ip, e := netip.ParseAddr(s.MirrorHost)
		if e != nil || !ip.Is4() || !ip.IsPrivate() || !validPart(s.MirrorShare) || !validPart(s.MirrorUser) || s.MirrorPassword == "" || len(s.MirrorPassword) > 512 || len(s.MirrorPath) > 512 {
			return errConfig
		}
		for _, v := range strings.Split(s.MirrorPath, "/") {
			if !validPart(v) {
				return errConfig
			}
		}
		if s.MirrorSSID != "" && (!validSSID(s.MirrorSSID) || s.MirrorSSID == s.SSID) {
			return errConfig
		}
		if s.MirrorHost == s.Host && s.MirrorShare == s.Share && s.MirrorPath == s.Path {
			return errConfig
		}
	}
	if s.Notice != "" {
		u, e := url.Parse(s.NoticeURL)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(s.NoticeURL) > 1200 || len(s.Chat) > 100 {
			return errConfig
		}
		switch s.Notice {
		case "webhook", "bark":
		case "wechat":
			if u.Hostname() != "qyapi.weixin.qq.com" {
				return errConfig
			}
		case "telegram":
			if u.Hostname() != "api.telegram.org" || s.Chat == "" {
				return errConfig
			}
		default:
			return errConfig
		}
	}
	return nil
}
func (s Settings) unixIDs() (uint32, uint32, bool) {
	a, b, ok := strings.Cut(s.User, "-")
	u, e := strconv.ParseUint(a, 10, 32)
	g, f := strconv.ParseUint(b, 10, 32)
	return uint32(u), uint32(g), ok && e == nil && f == nil && u != 0 && g != 0
}
func (s Settings) base() string { return s.Path }
func (s Settings) address() string {
	port := s.Port
	if port == 0 {
		port = map[string]int{"": 445, "sftp": 22, "dav": 443, "nfs": 2049}[s.Protocol]
	}
	return net.JoinHostPort(s.Host, strconv.Itoa(port))
}
func (s Settings) connect(ctx context.Context, fn func(archive.Target) error) error {
	if s.validate() != nil {
		return errConfig
	}
	switch s.Protocol {
	case "sftp":
		return archive.WithSFTP(ctx, s.address(), s.Share, s.User, s.Password, s.Pin, fn)
	case "dav":
		return archive.WithDAV(ctx, s.address(), s.Share, s.User, s.Password, fn)
	case "nfs":
		uid, gid, _ := s.unixIDs()
		return archive.WithNFS(ctx, s.Host, path.Join("/", s.Share), uid, gid, fn)
	default:
		return archive.WithSMB(ctx, s.address(), s.Share, s.User, s.Password, fn)
	}
}
func (s Settings) secondary() Settings {
	s.Host, s.Share, s.Path, s.User, s.Password = s.MirrorHost, s.MirrorShare, s.MirrorPath, s.MirrorUser, s.MirrorPassword
	s.Protocol, s.Pin, s.Port, s.WakeMAC = "", "", 0, ""
	s.MirrorHost, s.MirrorPassword, s.MirrorSSID = "", "", ""
	return s
}

type targetWork func(Settings, string, archive.Target, func(archive.Progress)) error

func (s Settings) routeToMirror(ssid string) bool {
	return s.MirrorHost != "" && s.MirrorSSID != "" && s.MirrorSSID == ssid
}

// A speed test writes one temporary file. When both destinations are
// selected, the Network page explicitly labels it as a primary NAS test.
func (s Settings) speedTarget(ssid string) Settings {
	if s.routeToMirror(ssid) {
		return s.secondary()
	}
	return s
}

func (s Settings) targetSlots(ssid string) []int {
	if s.MirrorHost == "" {
		return []int{0}
	}
	if s.MirrorSSID == "" {
		return []int{0, 1}
	}
	if s.routeToMirror(ssid) {
		return []int{1}
	}
	return []int{0}
}

func runDestinations(ctx context.Context, cfg profile, ssid, trigger string, notify func(archive.Progress), work targetWork) error {
	s := cfg.Settings
	targets := s.targetSlots(ssid)
	var incomplete bool
	var prior *archive.Summary
	var sent, wire, offset int64
	for idx, slot := range targets {
		dest, rev := s, cfg.Revision
		if slot == 1 {
			dest = s.secondary()
			rev += "-second"
		}
		if dest.WakeMAC != "" {
			wake(ctx, dest)
		}
		var last archive.Progress
		err := dest.connect(ctx, func(t archive.Target) error {
			return work(dest, rev, t, func(p archive.Progress) {
				p.Sent += sent
				p.Wire += wire
				p.Offset += offset
				last = p
				if idx > 0 {
					p.SpaceKnown = false
				}
				if idx < len(targets)-1 || prior != nil {
					p.Snapshot = nil
				}
				notify(p)
			})
		})
		if auditing(trigger) && err == archive.ErrVerify && last.Snapshot != nil {
			incomplete = true
		} else if err != nil {
			return err
		}
		if last.Snapshot != nil {
			if prior != nil {
				if e := mergeReports(prior, last.Snapshot); e != nil {
					return e
				}
				if auditing(trigger) {
					last.Verified = last.Snapshot.Files - last.Snapshot.Pending
					last.Existing = last.Verified
				}
				last.SpaceKnown = false
				notify(last)
			}
			prior = last.Snapshot
			sent, wire, offset = last.Sent, last.Wire, last.Offset
		}
	}
	if incomplete {
		return archive.ErrVerify
	}
	return nil
}
func mergeReports(a, b *archive.Summary) error {
	if a.Files != b.Files || len(a.Entries) != len(b.Entries) {
		return archive.ErrChanged
	}
	for i, x := range a.Entries {
		y := &b.Entries[i]
		if x.ID != y.ID || x.Digest == "" || x.Digest != y.Digest {
			return archive.ErrChanged
		}
		if x.State != "verified" {
			if y.State == "verified" {
				b.Pending++
				b.PendingBytes += y.Size
				y.State = x.State
			}
			if x.State == "mismatch" {
				y.State = x.State
			}
			delete(b.Stamps, y.ID)
		}
	}
	return nil
}
func (c *controller) sendNotice(ctx context.Context, s Settings, phase string, verified, total int) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		text := fmt.Sprintf("Action 5 Pro · %s · %d/%d", phase, verified, total)
		var v any = map[string]any{"status": phase, "verified": verified, "files": total}
		switch s.Notice {
		case "telegram":
			v = map[string]string{"chat_id": s.Chat, "text": text}
		case "wechat":
			v = map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}
		case "bark":
			v = map[string]string{"title": "Action 5 Pro", "body": text}
		}
		data, _ := json.Marshal(v)
		req, e := http.NewRequestWithContext(ctx, "POST", s.NoticeURL, bytes.NewReader(data))
		if e != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		client := http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if r, e := client.Do(req); e == nil {
			r.Body.Close()
		}
	}()
}
