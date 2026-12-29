package main

import (
	"bytes"
	"camera-backup/archive"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"time"
)

func onNetwork(ctx context.Context, ssid string) bool {
	check, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	link, e := exec.CommandContext(check, "/usr/sbin/iw", "dev", "wlan0", "link").Output()
	if e != nil {
		return false
	}
	return ssid != "" && parseAP(string(link)).name == ssid
}
func transition(ctx context.Context, action string, s Settings) error {
	timeout := 65 * time.Second
	if action == "recover" {
		timeout = 45 * time.Second
	}
	ctx, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	cmd := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-B", runtimeDir+"/network.py", action)
	if action == "join" || action == "manual" {
		b, e := json.Marshal(map[string]string{"SSID": s.SSID, "WiFiKey": s.WiFiKey, "Band": s.Band, "Address": s.Address, "Gateway": s.Gateway, "DNS": s.DNS})
		if e != nil {
			return e
		}
		cmd.Stdin = bytes.NewReader(b)
	}
	return cmd.Run()
}
func recoverNetwork() error {
	if _, err := os.Stat(runtimeDir + "/network/manual"); err == nil {
		return nil
	}
	if _, err := os.Lstat(runtimeDir + "/network"); os.IsNotExist(err) {
		return nil
	}
	if transition(context.Background(), "recover", Settings{}) != nil {
		return errRestore
	}
	return nil
}

type networkOps struct {
	online   func(context.Context, string) bool
	switchTo func(context.Context, string, Settings) error
	recover  func() error
}

func withNetwork(ctx context.Context, s Settings, notify func(archive.Progress), work func() error) error {
	return (networkOps{onNetwork, transition, recoverNetwork}).run(ctx, s, notify, work)
}
func (ops networkOps) run(ctx context.Context, s Settings, notify func(archive.Progress), work func() error) (err error) {
	if e := ops.recover(); e != nil {
		return e
	}
	if ops.online(ctx, s.SSID) {
		return work()
	}
	if !s.Switch {
		return errNetwork
	}
	defer func() {
		notify(archive.Progress{Phase: "restoring"})
		if e := ops.recover(); e != nil {
			err = e
		}
	}()
	if ops.switchTo(ctx, "join", s) != nil || !ops.online(ctx, s.SSID) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errNetwork
	}
	return work()
}
