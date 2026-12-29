package main

import (
	"context"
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
