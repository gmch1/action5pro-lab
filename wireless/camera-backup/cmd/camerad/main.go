// camerad owns device jobs. Phone pairing opens a short-lived HTTPS listener.
package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"camera-backup/archive"
)

const (
	socket = "/run/ac204-nas-ui/backup.sock"
	store  = "/mnt/media_rw/emulated"
)

type progress struct {
	phase                 string
	percent, index, count int
}
type task func(context.Context, func(archive.Progress)) error
type controller struct {
	maintenanceState
	ssh supportSSH
	// These are ephemeral handles, scoped to the paired UI. Never persist them.
	controlKey, clipOwner, clipID, reportID, settingsKey string
	clipStop                                             context.CancelFunc
	clipStatus                                           string
	desktopCode                                          string
	attempts                                             int
	awake                                                context.CancelFunc
	showingQR                                            bool
	ticket                                               ticket
	remote                                               bool

	fullReport     []archive.Entry
	rescan         chan struct{}
	catalog        []archive.Entry
	selection      []string
	issues         map[string]string
	powerAt        time.Time
	retryAt        time.Time
	retries        int
	lanBusy        bool
	report         diagnostic
	dash           dashboard
	probe          dashboard
	index          map[string]bool
	complete       *archive.Summary
	history        []record
	meter          meter
	failedFile     string
	interrupt      context.CancelCauseFunc
	paused         bool
	wifi           wireless
	mu             sync.Mutex
	current        progress
	cancel         context.CancelFunc
	work           task
	lab            bool
	wg             sync.WaitGroup
	cfg            profile
	dir            string
	last           record
	trigger        string
	pair           *pairSession
	resume         bool
	shutdownAt     time.Time
	setupDelay     int
	suppressCharge bool
	extraAttempts  int
	chargeReady    bool
}

var errUnsafe = errors.New("device unavailable")

func read(path string) string { b, _ := os.ReadFile(path); return strings.TrimSpace(string(b)) }

var (
	errUnplugged = errors.New("external power required")
	errHot       = errors.New("battery too hot")
	errLow       = errors.New("battery too low")
	errShooting  = errors.New("media in use")
)

func deviceReady(power bool) bool { return readiness(power) == nil }
func readiness(power bool) error {
	if power && !externalPower() {
		return errUnplugged
	}
	temp, e := strconv.Atoi(read("/sys/class/power_supply/battery/temp"))
	if e != nil || temp < 0 {
		return errUnsafe
	}
	if temp >= 430 {
		return errHot
	}
	charge, e := strconv.Atoi(read("/sys/class/power_supply/battery/capacity"))
	if e != nil || charge < 0 || charge > 100 {
		return errUnsafe
	}
	if charge < 20 {
		return errLow
	}
	mounted := false
	for _, line := range strings.Split(read("/proc/self/mountinfo"), "\n") {
		f := strings.Fields(line)
		if len(f) > 4 && f[4] == store {
			mounted = true
			break
		}
	}
	if !mounted {
		return errStorage
	}
	// Any outstanding media use by camera or playback defers this run.
	for _, process := range []string{"dji_camera3", "dji_media_server"} {
		found := false
		procs, err := filepath.Glob("/proc/[0-9]*/comm")
		if err != nil {
			return errUnsafe
		}
		for _, comm := range procs {
			exe, _ := os.Readlink(filepath.Join(filepath.Dir(comm), "exe"))
			if exe != "/usr/bin/"+process {
				continue
			}
			found = true
			folder := filepath.Join(filepath.Dir(comm), "fd")
			fds, err := os.ReadDir(folder)
			if err != nil {
				return errUnsafe
			}
			for _, fd := range fds {
				path, e := os.Readlink(filepath.Join(folder, fd.Name()))
				if e != nil && !os.IsNotExist(e) {
					return errUnsafe
				}
				if strings.HasPrefix(path, "/mnt/media_rw/") && strings.Contains(path, "/DCIM/") {
					return errShooting
				}
			}
		}
		if !found {
			return errUnsafe
		}
	}
	return nil
}

func backup(ctx context.Context, cfg profile, dir string, lab bool, trigger string, keys []string, notify func(archive.Progress)) error {
	if fullAudit(trigger) {
		cfg.Days = 0
		cfg.Photos = true
		cfg.Sidecars = true

	}
	s := cfg.Settings
	check := trigger == "check" || trigger == "configure"
	if err := recoverNetwork(); err != nil {
		return err
	}
	if e := readyFor(s); e != nil {
		return e
	}
	var media []archive.Source
	same := func() bool { return true }
	if !check && trigger != "discard" {
		var e error
		media, same, e = sources(ctx, s, lab)
		if trigger == "auditcard" && len(media) < 2 {
			return errStorage
		}
		if e != nil {
			return e
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !same() {
					cancel(errStorage)
					return
				}
				if e := readyFor(s); e != nil {
					cancel(e)
					return
				}
			}
		}
	}()
	defer close(done)
	err := withPower(ctx, powerCommand(), func(ctx context.Context) error {
		selected, e := cfg.choose(ctx)
		if e != nil {
			return e
		}
		opt := options(s)
		opt.Keys = keys
		opt.Audit = auditing(trigger)
		run := func(opt archive.Options, notify func(archive.Progress)) error {
			return withNetwork(ctx, selected, notify, func() error {
				return runDestinations(ctx, cfg, selected.SSID, trigger, notify, func(s Settings, revision string, t archive.Target, notify func(archive.Progress)) error {
					s.Path = s.base()
					if check {
						if err := probeTarget(t, s.Path); err != nil {
							return err
						}
						if cap, ok := t.(archive.Capacity); ok {
							free, known := cap.Space(s.Path)
							notify(archive.Progress{Phase: "validating", Free: free, SpaceKnown: known})
						}
						return nil
					}

					if auditing(trigger) {
						opt.Audit = true
						return archive.RunSources(ctx, media, s.Path, opt, t, notify)
					}
					var dst archive.Target = t
					if s.Protocol == "dav" && trigger == "discard" {
						return nil
					}
					if !lab && revision != "" && s.Protocol != "dav" {
						tr := &tracked{Target: t, journal: filepath.Join(dir, "partial-"+revision+".json"), revision: revision, prefix: s.Path}
						if err := tr.recover(); err != nil {
							return err
						}
						if trigger == "discard" {
							return tr.discard()
						}
						dst = tr
					}
					return archive.RunSources(ctx, media, s.Path, opt, dst, notify)
				})
			})
		}
		if check || trigger == "discard" || lab {
			return run(opt, notify)
		}
		return incremental(ctx, dir, cfg, selected.SSID, media, opt, notify, run)
	})
	if cause := context.Cause(ctx); cause != nil && (err == nil || err == context.Canceled) {
		return cause
	}
	if err == nil && !same() {
		return errStorage
	}
	if err == nil {
		return readyFor(s)
	}
	return err
}

func main() {
	if !strings.Contains("\n"+read("/build.prop")+"\n", "\nro.product.name=qcs8550_ac204\n") {
		os.Exit(2)
	}
	lab := len(os.Args) == 2 && os.Args[1] == "--lab"
	service := len(os.Args) == 2 && os.Args[1] == "--service"
	if len(os.Args) != 1 && !lab && !service {
		os.Exit(2)
	}
	syscall.Umask(0077)
	dir, err := os.Lstat(filepath.Dir(socket))
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 || dir.Sys().(*syscall.Stat_t).Uid != 0 {
		os.Exit(2)
	}
	c := controller{current: progress{phase: "idle"}, lab: lab, dir: persistent, setupDelay: 12, rescan: make(chan struct{}, 1)}
	if service {
		exe, err := os.Executable()
		if err != nil {
			os.Exit(2)
		}
		c.release = filepath.Base(filepath.Dir(exe))
		c.service = true
		c.probing = transactionPending(c.dir)
		c.inPlace = c.probing && inPlaceUpdate(c.dir, read("/proc/sys/kernel/random/boot_id"))
	}
	if lab {
		c.dir = runtimeDir
	}
	if os.MkdirAll(c.dir, 0700) != nil {
		os.Exit(2)
	}
	info, err := os.Lstat(c.dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		os.Exit(2)
	}
	lock, e := os.OpenFile(runtimeDir+"/daemon.lock", os.O_CREATE|os.O_RDWR, 0600)
	if e != nil || syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		os.Exit(2)
	}
	defer lock.Close()
	if !service {
		input := bufio.NewScanner(io.LimitReader(os.Stdin, 4096))
		var fields [6]string
		for i := range fields {
			if !input.Scan() || input.Text() == "" {
				os.Exit(2)
			}
			fields[i] = input.Text()
		}
		os.Stdin.Close()
		settings := Settings{Host: fields[0], Share: fields[1], Path: fields[2], SSID: fields[3], User: fields[4], Password: fields[5]}
		if settings.validate() != nil {
			os.Exit(2)
		}
		c.cfg = profile{Settings: settings, Revision: id()}
	} else {
		if err := load(c.dir+"/settings.json", &c.cfg); err != nil || !serial.MatchString(c.cfg.Revision) {
			if !os.IsNotExist(err) {
				c.fault = "config"
			}
			c.cfg = profile{}
			c.current.phase = "unconfigured"
		} else if c.cfg.validate() != nil {
			c.current.phase = "unconfigured"
			c.cfg.Charging = false
			c.cfg.Shutdown = false
			c.cfg.Resume = false
		}
	}
	if c.cfg.SSID != "" && c.cfg.lookup(c.cfg.SSID) < 0 {
		c.cfg.rememberPrimary()
	}
	c.loadDashboard()
	if c.recoverState() != nil {
		c.fault = "journal"
		c.current.phase = "save_failed"
		c.cfg.Charging = false
		c.cfg.Shutdown = false
	}
	if !c.probing && recoverNetwork() != nil {
		c.fault = "network"
		c.current.phase = "restore_failed"
	}
	if st, e := os.Lstat(socket); e == nil && st.Mode()&os.ModeSocket != 0 {
		os.Remove(socket)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	l, err := net.Listen("unix", socket)
	if err != nil {
		os.Exit(3)
	}
	defer l.Close()
	go func() { <-ctx.Done(); l.Close() }()
	if !lab {
		go c.startJobs(ctx)
	}
	for {
		peer, e := l.Accept()
		if e != nil {
			break
		}
		peer.SetDeadline(time.Now().Add(time.Second))
		line, e := bufio.NewReader(io.LimitReader(peer, 2048)).ReadString('\n')
		if e == nil && line == "maintain\n" {
			c.wg.Add(1)
			go func(conn net.Conn) { defer c.wg.Done(); c.lease(ctx, conn, 15*time.Second) }(peer)
			continue
		}
		if e == nil {
			io.WriteString(peer, c.handle(ctx, strings.TrimSuffix(line, "\n")))
		}
		peer.Close()
	}
	stop()
	c.mu.Lock()
	c.mu.Unlock()
	c.wg.Wait()
}

func readyFor(s Settings) error {
	if err := readiness(true); err != nil {
		return err
	}
	charge, _ := strconv.Atoi(read("/sys/class/power_supply/battery/capacity"))
	if charge < s.Minimum {
		return errLow
	}
	return nil
}

func fullAudit(trigger string) bool { return trigger == "auditall" || trigger == "auditcard" }
func auditing(trigger string) bool  { return trigger == "audit" || fullAudit(trigger) }
