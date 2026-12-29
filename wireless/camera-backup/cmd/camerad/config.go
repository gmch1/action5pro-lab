package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"camera-backup/archive"
)

const runtimeDir = "/run/ac204-nas-ui"
const persistent = "/data/ac204-nas"

type Settings struct {
	Dashcam                                                                     bool `json:"Dashcam,omitempty"` // accepted only for older settings files
	Address, Gateway, DNS                                                       string
	Protocol, Pin                                                               string
	Port                                                                        int
	MirrorHost, MirrorUser, MirrorShare, MirrorPassword, MirrorPath, MirrorSSID string
	Notice, NoticeURL, Chat                                                     string
	Device, Project                                                             string
	Minimum, MBps                                                               int
	StartHour, EndHour                                                          int
	After, WakeMAC, Band                                                        string
	Retry                                                                       bool
	Days                                                                        int
	DateFolder                                                                  string
	Host, Share, Path, User, Password                                           string
	SSID, WiFiKey                                                               string
	SD                                                                          bool `json:"SD,omitempty"` // legacy field; allocation follows mounted media
	Photos, Sidecars, KeepBoth                                                  bool
	Switch, Charging, Shutdown, Resume                                          bool
}

var errConfig = errors.New("configuration required")
var errStorage = errors.New("storage unavailable")
var errRestore = errors.New("network recovery needed")
var errNetwork = errors.New("network unavailable")
var errJournal = errors.New("state not saved")

func validPart(s string) bool {
	return s != "" && len(s) <= 160 && s != "." && s != ".." && !strings.HasSuffix(s, ".") && s == strings.TrimSpace(s) && !strings.ContainsAny(s, "/\\:*?\"<>|") && strings.IndexFunc(s, unicode.IsControl) < 0
}
func (s Settings) validate() error {
	if s.Minimum != 0 && (s.Minimum < 20 || s.Minimum > 100) || s.MBps < 0 || s.MBps > 100 || s.StartHour < 0 || s.StartHour > 23 || s.EndHour < 0 || s.EndHour > 23 {
		return errConfig
	}
	if s.After != "" && s.After != "off" && s.After != "idle" && s.After != "awake" || s.Band != "" && s.Band != "prefer" && s.Band != "5" {
		return errConfig
	}
	if s.WakeMAC != "" {
		if a, e := net.ParseMAC(s.WakeMAC); e != nil || len(a) != 6 || a[0]&1 != 0 {
			return errConfig
		}
	}
	switch s.Days {
	case 0, 1, 7, 30:
	default:
		return errConfig
	}
	switch s.DateFolder {
	case "", "day", "month":
	default:
		return errConfig
	}
	if err := s.advanced(); err != nil {
		return err
	}
	ip, e := netip.ParseAddr(s.Host)
	if e != nil || !ip.Is4() || !ip.IsPrivate() || !validRoot(s.Share, s.Protocol) || !validPart(s.User) || (s.Protocol != "nfs" && len(s.Password) == 0) || len(s.Password) > 512 || len(s.Path) > 512 {
		return errConfig
	}
	for _, v := range strings.Split(s.Path, "/") {
		if !validPart(v) {
			return errConfig
		}
	}
	if len(s.SSID) < 1 || len(s.SSID) > 32 || strings.IndexFunc(s.SSID, unicode.IsControl) >= 0 || s.SSID != strings.TrimSpace(s.SSID) {
		return errConfig
	}
	if s.Switch && (len(s.WiFiKey) < 8 || (len(s.WiFiKey) > 63 && !rawKey.MatchString(s.WiFiKey)) || strings.IndexFunc(s.WiFiKey, unicode.IsControl) >= 0) {
		return errConfig
	}
	return nil
}

func save(path string, v any) error {
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, ".saving-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(v)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	parent, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer parent.Close()
	return parent.Sync()
}
func load(path string, v any) error { return loadLimited(path, v, 32768) }
func loadLimited(path string, v any, limit int64) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > limit {
		return errConfig
	}
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errConfig
	}
	return nil
}

type volume struct{ mount, dev, id string }

func volumes(raw string, sd bool) ([]volume, error) {
	var internal, card volume
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		sep := strings.Index(line, " - ")
		if sep < 0 {
			continue
		}
		tail := strings.Fields(line[sep+3:])
		if len(tail) < 2 {
			continue
		}
		v := volume{f[4], tail[1], f[0] + ":" + f[2]}
		switch {
		case f[4] == store:
			if internal.mount != "" {
				return nil, errStorage
			}
			internal = v
		case sd && strings.HasPrefix(f[4], "/mnt/media_rw/") && cardDevice.MatchString(v.dev):
			if card.mount != "" {
				return nil, errStorage
			}
			card = v
		}
	}
	if internal.mount == "" || sd && card.mount == "" {
		return nil, errStorage
	}
	result := []volume{internal}
	if sd {
		result = append(result, card)
	}
	return result, nil
}

var rawKey = regexp.MustCompile("^[0-9a-fA-F]{64}$")
var serial = regexp.MustCompile("^[A-Za-z0-9-]{3,64}$")

var cardDevice = regexp.MustCompile("^/dev/(?:block/)?(mmcblk[0-9]+)(?:p[0-9]+)?$")
var cardCID = regexp.MustCompile("^[a-fA-F0-9]{32}$")

func getID(ctx context.Context, device, sysRoot string) (string, error) {
	match := cardDevice.FindStringSubmatch(device)
	if match == nil {
		return "", errStorage
	}
	cid := read(filepath.Join(sysRoot, "class/block", match[1], "device/cid"))
	if cardCID.MatchString(cid) && cid != strings.Repeat("0", 32) {
		digest := sha256.Sum256([]byte(strings.ToLower(cid)))
		return fmt.Sprintf("card-%x", digest[:12]), nil
	}
	// This camera ships Toybox blkid, which has no util-linux -o option.
	t, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	raw, err := exec.CommandContext(t, "/bin/blkid", "-U", device).Output()
	uid := strings.TrimSpace(string(raw))
	if err != nil || !serial.MatchString(uid) {
		return "", errStorage
	}
	return "vol-" + uid, nil
}

func sources(ctx context.Context, s Settings, lab bool) ([]archive.Source, func() bool, error) {
	mounts := func() ([]volume, error) {
		raw := read("/proc/self/mountinfo")
		if lab {
			return volumes(raw, false)
		}
		return storageMounts(raw)
	}
	baseline, e := mounts()
	if e != nil {
		return nil, nil, e
	}
	same := func() bool {
		current, err := mounts()
		if err != nil || len(current) != len(baseline) {
			return false
		}
		for i, v := range current {
			if v != baseline[i] {
				return false
			}
		}
		return true
	}
	var src []archive.Source
	for i, v := range baseline {
		root, folder := v.mount+"/DCIM", "Internal"
		if lab {
			root, folder = store+"/.ac204-lab-1227", "Demo"
		}
		if i != 0 {
			uid, err := getID(ctx, v.dev, "/sys")
			if err != nil {
				return nil, nil, err
			}
			folder = "SD/" + uid
		}
		src = append(src, archive.Source{Root: root, Folder: folder, Identity: func() (string, error) {
			if !same() {
				return "", errStorage
			}
			return v.id, nil
		}})
	}
	return src, same, nil
}

// Check write permissions and no-replace rename in the exact candidate folder.
// All names are unique to this test. No existing object is removed.
func probeTarget(t archive.Target, base string) (err error) {
	return probeBytes(t, base, 24)
}
func probeBytes(t archive.Target, base string, size int) (err error) {
	b := make([]byte, size)
	if _, err = rand.Read(b[:]); err != nil {
		return err
	}
	if err = t.MkdirAll(base, 0700); err != nil {
		return err
	}
	name := filepath.Join(base, fmt.Sprintf(".ac204-check-%x", b[:24]))
	f, err := t.CreateExclusive(name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, t.Remove(name)) }()
	n, err := f.Write(b[:])
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err = t.RenameExclusive(name, name+".ok"); err != nil {
		return err
	}
	name += ".ok"
	r, e := t.Open(name)
	if e != nil {
		return e
	}
	got := make([]byte, size)
	_, e = io.ReadFull(r, got[:])
	if e = errors.Join(e, r.Close()); e != nil {
		return e
	}
	if !bytes.Equal(got, b) {
		return archive.ErrVerify
	}
	return nil
}
