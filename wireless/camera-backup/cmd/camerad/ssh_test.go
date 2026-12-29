package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSSHPhysicalOnly(t *testing.T) {
	c := controller{pair: &pairSession{}}
	if _, ok := c.perform(context.Background(), request{Action: "ssh on"}); ok {
		t.Fatal("web SSH")
	}
	if !strings.Contains(c.handle(context.Background(), "ssh on"), " busy\n") {
		t.Fatal("pairing must block startup")
	}
	c.lab = true
	if c.handle(context.Background(), "ssh on") != "error\n" {
		t.Fatal("lab mode")
	}
}
func TestSSHStatusAndIsolation(t *testing.T) {
	c := controller{}
	now := time.Now()
	c.ssh = supportSSH{state: "on", ip: "192.0.2.1", until: now.Add(60 * time.Second)}
	if got := c.sshReply(now); got != "W1 ssh 192.0.2.1 on\n535348 2222 1 0\n.\n" {
		t.Fatal(got)
	}
	line := strings.Join(sshArgs(c.ssh.ip), " ")
	for _, want := range []string{"RuntimeMaxSec=1800s", "-l wlan0", "-p 192.0.2.1:2222", "-j -k", "BindPaths="} {
		if !strings.Contains(line, want) {
			t.Fatal(want)
		}
	}
}

func TestTemporarySSHCode(t *testing.T) {
	now := time.Now()
	x := supportSSH{state: "on", pam: true, until: now.Add(sshTTL)}
	x.issue(now)
	if len(x.pin) != 6 || strings.Trim(x.pin, "0123456789") != "" || x.validPIN(now.Add(3*time.Minute)) {
		t.Fatal("code or lifetime")
	}
	x.pin = "001234"
	c := controller{ssh: x}
	if !strings.Contains(c.sshReply(now), "303031323334 2222 30 1") {
		t.Fatal("display lost leading zero")
	}
	for i := 0; i < 4; i++ {
		if x.consume("123456", now) || !x.validPIN(now) {
			t.Fatal("attempt count")
		}
	}
	if x.consume("654321", now) || x.consume("001234", now) || x.pin != "" {
		t.Fatal("lockout")
	}
	x.issue(now)
	code := x.pin
	if !x.consume(code, now) || x.consume(code, now) || x.state != "on" {
		t.Fatal("single use or listener state")
	}
	x.issue(x.until.Add(-time.Second))
	if x.validPIN(x.until) {
		t.Fatal("outlived listener")
	}
}
func TestSSHLocalNetwork(t *testing.T) {
	if station("type AP\n") || station("") || station("type managed-extra") || !station("Interface wlan0\n\ttype managed\n") {
		t.Fatal("station mode")
	}
	addr := []net.Addr{&net.IPNet{IP: net.IPv4(192, 168, 5, 1), Mask: net.CIDRMask(25, 32)}}
	for peer, want := range map[string]bool{"192.168.5.2": true, "192.168.5.1": false, "192.168.5.130": false, "127.0.0.1": false, "::1": false, "": false} {
		if localPeer("192.168.5.1", peer, addr) != want {
			t.Fatal(peer)
		}
	}
	args := strings.Join(sshStartArgs("192.168.5.1", true), " ")
	if !strings.Contains(args, "BindReadOnlyPaths="+pinDir+"/pam.d:/etc/pam.d "+pinDir+"/dropbear") || strings.Contains(args, " -k ") || !strings.Contains(args, "-l wlan0") {
		t.Fatal(args)
	}
}
