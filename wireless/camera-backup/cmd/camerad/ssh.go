package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Only the root-only rear display socket accepts these commands. The paired
// browser may neither start an SSH listener nor add authorized keys.
const (
	sshDir  = persistent + "/ssh"
	sshUnit = "ac204-support-ssh.service"
	sshPort = 2222
	sshTTL  = 30 * time.Minute
)

type supportSSH struct {
	busy, pam       bool
	pin             string
	pinUntil        time.Time
	tries           int
	state, ip, ssid string
	until           time.Time
}

func sshArgs(ip string) []string {
	return []string{"--collect", "--unit=" + sshUnit, "--property=RuntimeMaxSec=1800s", "--property=TimeoutStopSec=4s",
		"--property=UMask=0077", "--property=LimitCORE=0", "--property=BindPaths=" + sshDir + "/home:/home/root",
		sshDir + "/dropbear", "-F", "-E", "-j", "-k", "-l", "wlan0", "-r", sshDir + "/host", "-p", net.JoinHostPort(ip, strconv.Itoa(sshPort)), "-P", "/run/ac204-support-ssh.pid"}
}
func sshEndpoint(ip string) string { return net.JoinHostPort(ip, strconv.Itoa(sshPort)) }
func sshListening(ip string) bool {
	conn, e := net.DialTimeout("tcp4", sshEndpoint(ip), 300*time.Millisecond)
	if e != nil {
		return false
	}
	conn.Close()
	return true
}
func sshStop() error {
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	return exec.CommandContext(ctx, "systemctl", "stop", sshUnit).Run()
}
func sshReady(pam bool) bool {
	for _, dir := range []string{sshDir, sshDir + "/home", sshDir + "/home/.ssh"} {
		info, e := os.Lstat(dir)
		if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
			return false
		}
	}
	for _, path := range []string{"dropbear", "host", "home/.ssh/authorized_keys"} {
		info, e := os.Lstat(sshDir + "/" + path)
		if pam && path == "home/.ssh/authorized_keys" && os.IsNotExist(e) {
			continue
		}
		if e != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != 0 || (info.Size() == 0 && !(pam && path == "home/.ssh/authorized_keys")) || info.Mode().Perm()&0077 != 0 {
			return false
		}
	}
	raw, e := os.ReadFile(sshDir + "/dropbear")
	return e == nil && fmt.Sprintf("%x", sha256.Sum256(raw)) == "e10051b18e8e218bc61cf3570192990892c437e79b7fbbe3e84eb00c94cbf712"
}
func (c *controller) sshReply(now time.Time) string {
	x := c.ssh
	if x.state == "" {
		x.state = "off"
	}
	ip := c.wifi.ip
	if c.wifi.mode != "sta" {
		ip = "-"
	}
	if x.ip != "" {
		ip = x.ip
	}
	if ip == "" {
		ip = "-"
	}
	if x.busy {
		x.state = "working"
	}
	mins := max(0, int((x.until.Sub(now)+time.Minute-1)/time.Minute))
	label, flags := "SSH", 0
	if x.pam && x.state == "on" {
		flags = 2
		if x.validPIN(now) {
			label, flags = x.pin, 1
		}
	}
	return fmt.Sprintf("W1 ssh %s %s\n%x %d %d %d\n.\n", ip, x.state, label, sshPort, mins, flags)
}
func (c *controller) sshCommand(ctx context.Context, cmd string) string {
	op := strings.TrimSpace(cmd)
	x := &c.ssh
	if c.lab {
		return "error\n"
	}
	if strings.HasPrefix(op, "ssh auth") || op == "ssh renew" {
		return c.pinCommand(ctx, op)
	}
	if op == "ssh status" {
		c.refreshWifi(ctx)
		return c.sshReply(time.Now())
	}
	if x.busy || (op != "ssh on" && op != "ssh off") {
		return c.sshReply(time.Now())
	}
	start := op == "ssh on"
	if start && (x.state == "on" || c.wifiBusy() || c.cancel != nil || c.lanBusy || c.pair != nil || !c.powerAt.IsZero()) {
		if x.state != "on" {
			x.state = "busy"
		}
		return c.sshReply(time.Now())
	}
	if !start && x.state != "on" {
		return c.sshReply(time.Now())
	}
	x.pin = ""
	previous := *x
	x.busy = true
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		next := supportSSH{state: "off"}
		if start {
			next = launchSSH(ctx)
		} else if sshStop() != nil && managedListener() {
			next = previous
			next.busy = false
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.ssh = next
	}()
	return c.sshReply(time.Now())
}
func launchSSH(parent context.Context) supportSSH {
	pam := pinReady()
	if !sshReady(pam) {
		return supportSSH{state: "missing"}
	}
	ctx, stop := context.WithTimeout(parent, 8*time.Second)
	defer stop()
	a, ip, mode := actual(ctx)
	info, _ := iw(ctx, "info")
	if !station(info) || mode != "sta" || a.name == "" || !net.ParseIP(ip).IsPrivate() {
		return supportSSH{state: "network"}
	}
	if !deviceReady(false) {
		return supportSSH{state: "busy"}
	}
	if sshListening(ip) {
		return supportSSH{state: "occupied"}
	}
	if exec.CommandContext(ctx, "systemd-run", sshStartArgs(ip, pam)...).Run() != nil {
		return supportSSH{state: "failed"}
	}
	for i := 0; i < 12 && ctx.Err() == nil; i++ {
		if managedListener() && sshListening(ip) {
			x := supportSSH{state: "on", ip: ip, ssid: a.name, until: time.Now().Add(sshTTL), pam: pam}
			if pam {
				x.issue(time.Now())
			}
			return x
		}
		time.Sleep(120 * time.Millisecond)
	}
	sshStop()
	return supportSSH{state: "failed"}
}

const sshPID = "/run/ac204-support-ssh.pid"

func managedListener() bool { return listenerPath() != "" }
func listenerPath() string {
	pid, err := strconv.Atoi(read(sshPID))
	if err != nil || pid <= 1 {
		return ""
	}
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err == nil && (exe == sshDir+"/dropbear" || exe == pinDir+"/dropbear") {
		return exe
	}
	return ""
}

// Independent of the UI polling rate. systemd enforces the upper bound even
// if camerad exits. Recover the indicator after a service upgrade.
func (c *controller) watchSSH(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		c.mu.Lock()
		x := c.ssh
		initial := x
		c.mu.Unlock()
		if x.busy {
			continue
		}
		present := managedListener()
		if !present && x.state != "on" {
			continue
		}
		next := supportSSH{state: "off"}
		if present {
			ap, ip, mode := actual(ctx)
			if ctx.Err() != nil {
				return
			}
			if x.state != "on" {
				st, e := os.Stat(sshPID)
				if e != nil {
					continue
				}
				x.pam = listenerPath() == pinDir+"/dropbear"
				x.until = st.ModTime().Add(sshTTL)
				x.ip = ip
				x.ssid = ap.name
				x.state = "on"
			}
			info, _ := iw(ctx, "info")
			if !x.validPIN(time.Now()) {
				x.pin = ""
			}
			if station(info) && mode == "sta" && x.ip == ip && ap.name != "" && x.ssid == ap.name && time.Now().Before(x.until) {
				next = x
			} else if sshStop() != nil && managedListener() {
				x.pin = ""
				next = x
			}
		}
		c.mu.Lock()
		if !c.ssh.busy && c.ssh == initial {
			c.ssh = next
		}
		c.mu.Unlock()
	}
}
