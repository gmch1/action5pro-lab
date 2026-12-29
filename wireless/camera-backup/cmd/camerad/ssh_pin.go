package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"math/big"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

const pinDir = sshDir + "/pin"
const pinPolicy = "auth required " + pinDir + "/pam_camera.so\naccount required " + pinDir + "/pam_camera.so\n"

func pinReady() bool {
	for _, name := range []string{"", "/pam.d", "/pam.d/sshd", "/manifest", "/dropbear", "/pam_camera.so"} {
		info, err := os.Lstat(pinDir + name)
		if err != nil || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0077 != 0 {
			return false
		}
		if name == "" || name == "/pam.d" {
			if !info.IsDir() {
				return false
			}
		} else if !info.Mode().IsRegular() {
			return false
		}
	}
	if read(pinDir+"/pam.d/sshd") != strings.TrimSpace(pinPolicy) {
		return false
	}
	sums := strings.Fields(read(pinDir + "/manifest"))
	if len(sums) != 2 {
		return false
	}
	for i, name := range []string{"dropbear", "pam_camera.so"} {
		b, err := os.ReadFile(pinDir + "/" + name)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != sums[i] {
			return false
		}
	}
	return true
}

func sshStartArgs(ip string, pam bool) []string {
	args := sshArgs(ip)
	if !pam {
		return args
	}
	var out []string
	for _, arg := range args {
		switch arg {
		case sshDir + "/dropbear":
			out = append(out, "--property=BindReadOnlyPaths="+pinDir+"/pam.d:/etc/pam.d", pinDir+"/dropbear")
		case "-k": // Remote forwarding is compiled out of this build.
		default:
			out = append(out, arg)
		}
	}
	return out
}

func (x *supportSSH) issue(now time.Time) {
	x.pin = ""
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return
	}
	x.pin = fmt.Sprintf("%06d", n.Int64())
	x.pinUntil = now.Add(3 * time.Minute)
	if x.until.Before(x.pinUntil) {
		x.pinUntil = x.until
	}
	x.tries = 5
}
func (x supportSSH) validPIN(now time.Time) bool {
	return x.pam && x.state == "on" && !x.busy && x.pin != "" && x.tries > 0 && now.Before(x.pinUntil) && now.Before(x.until)
}

// Called under controller.mu so concurrent logins cannot reuse a code.
func (x *supportSSH) consume(code string, now time.Time) bool {
	if !x.validPIN(now) {
		return false
	}
	ok := subtle.ConstantTimeCompare([]byte(x.pin), []byte(code)) == 1
	x.tries--
	if ok || x.tries == 0 {
		x.pin = ""
	}
	return ok
}
func station(info string) bool {
	for _, line := range strings.Split(info, "\n") {
		if strings.TrimSpace(line) == "type managed" {
			return true
		}
	}
	return false
}
func (x supportSSH) sameNetwork(ctx context.Context) bool {
	info, e := iw(ctx, "info")
	if e != nil || !station(info) {
		return false
	}
	a, ip, mode := actual(ctx)
	return mode == "sta" && ip == x.ip && a.name != "" && a.name == x.ssid
}
func localPeer(ip, peer string, addrs []net.Addr) bool {
	p := net.ParseIP(peer)
	if p.To4() == nil || !p.IsPrivate() || p.Equal(net.ParseIP(ip)) {
		return false
	}
	for _, addr := range addrs {
		n, ok := addr.(*net.IPNet)
		if ok && n.IP.String() == ip && n.Contains(p) {
			return true
		}
	}
	return false
}
func (c *controller) pinCommand(parent context.Context, op string) string {
	x := &c.ssh
	ctx, cancel := context.WithTimeout(parent, 700*time.Millisecond)
	defer cancel()
	if c.wifiBusy() || x.busy || !x.pam || x.state != "on" || !managedListener() {
		return "no\n"
	}
	if op == "ssh renew" {
		if x.sameNetwork(ctx) {
			x.issue(time.Now())
		}
		return c.sshReply(time.Now())
	}
	f := strings.Fields(op)
	if len(f) != 4 || f[1] != "auth" || !x.validPIN(time.Now()) {
		return "no\n"
	}
	iface, e := net.InterfaceByName("wlan0")
	if e != nil {
		return "no\n"
	}
	addrs, e := iface.Addrs()
	if e == nil && localPeer(x.ip, f[2], addrs) && x.sameNetwork(ctx) && x.consume(f[3], time.Now()) {
		return "ok\n"
	}
	return "no\n"
}
