package main

import (
	"context"
	"strings"
	"testing"
)

func TestScanSort(t *testing.T) {
	raw := `BSS 01
 freq: 5220
 signal: -75.00 dBm
 SSID: home
 * Authentication suites: PSK
BSS 02
 freq: 2412
 signal: -36 dBm
 SSID: home
 * Authentication suites: PSK
BSS 03
 freq: 2412
 signal: -20.5 dBm
 SSID: home
BSS 04
 freq: 2412
 signal: -30.00 dBm
 SSID: \xe5\xae\xb6
 * Authentication suites: SAE
BSS 05
 freq: 2412
 signal: -29 dBm
 SSID: \x00\x01`
	rows := scanList(raw)
	if len(rows) != 2 || rows[0].name != "家" || rows[0].protected || rows[1].db != -36 || rows[1].name != "home" {
		t.Fatal(rows)
	}
}
func TestProfileIsolation(t *testing.T) {
	p := profile{Settings: sample()}
	p.rememberPrimary()
	p2, e := modify(p, "join", "second", "12345678")
	if e != nil || p2.allowed("second") || p.lookup("second") >= 0 || len(p2.Networks[1].Key) != 64 {
		t.Fatal(e)
	}
	p3, e := modify(p2, "allow", "second", "")
	if e != nil || !p3.allowed("second") || p3.SSID != "second" || !p3.Switch {
		t.Fatal(e)
	}
	p4, e := modify(p3, "auto", "second", "")
	if e != nil || !p4.Networks[1].Auto || p3.Networks[1].Auto {
		t.Fatal(e)
	}
	c := controller{cfg: p4}
	snap := c.wifiSnapshot()
	if strings.Contains(snap, p4.WiFiKey) || strings.Contains(snap, p4.Password) || strings.Contains(snap, "12345678") {
		t.Fatal("secret in reply")
	}
	p5, e := modify(p4, "forget", "second", "")
	if e != nil || p5.lookup("second") >= 0 || p5.SSID != p.SSID || p5.WiFiKey != p.WiFiKey {
		t.Fatal(e)
	}
	p6, e := modify(p5, "deny", p.SSID, "")
	if e != nil || p6.allowed(p.SSID) || p6.Switch {
		t.Fatal(e)
	}
}
func TestRejectMalformedWifi(t *testing.T) {
	c := controller{}
	for _, line := range []string{"wifi join 0a 6161", "wifi forget XY", "wifi join 00", "wifi join 4142 zz"} {
		if c.handle(context.Background(), line) != "error\n" {
			t.Fatal(line)
		}
	}
	for _, s := range []string{"123", "1234567", "password\n", ""} {
		if _, e := modify(profile{}, "join", "wifi", s); e == nil {
			t.Fatal("bad key")
		}
	}
}
func TestWifiMutualExclusion(t *testing.T) {
	c := controller{}
	c.wifi.active = func() {}
	if c.begin(context.Background(), "start", 0, nil) {
		t.Fatal("backup raced wifi")
	}
	c.wifi.active = nil
	c.cancel = func() {}
	if !strings.Contains(c.handle(context.Background(), "wifi scan"), "busy") {
		t.Fatal("wifi raced backup")
	}
}

func TestWirelessSavedWithoutNAS(t *testing.T) {
	p, err := modify(profile{}, "join", "house", "sample-pass")
	if err != nil || p.validate() == nil || p.allowed("house") {
		t.Fatal("Wi-Fi must work without NAS consent")
	}
	if len(p.Networks) != 1 || p.Networks[0].Key == "sample-pass" {
		t.Fatal("bad profile")
	}
	p.Revision = "test123"
	path := t.TempDir() + "/settings.json"
	if err = save(path, p); err != nil {
		t.Fatal(err)
	}
	var restored profile
	if load(path, &restored) != nil || restored.lookup("house") != 0 || restored.Networks[0] != p.Networks[0] {
		t.Fatal("reload")
	}
}
func TestSnapshotIsBounded(t *testing.T) {
	c := controller{}
	for i := 0; i < 150; i++ {
		c.wifi.points = append(c.wifi.points, accessPoint{name: strings.Repeat("A", 28) + string(rune(0x4e00+i)), db: -120, freq: 5200})
	}
	msg := c.wifiSnapshot()
	if len(msg) >= 8192 || strings.Count(msg, "\n") != 66 {
		t.Fatal(len(msg))
	}
}
func TestBusyWiFiDuringBackup(t *testing.T) {
	c := controller{cancel: func() {}}
	if !strings.Contains(c.handle(context.Background(), "wifi ap"), "busy") {
		t.Fatal("unexpected disconnect")
	}
	if c.wifi.active != nil {
		t.Fatal("unexpected job")
	}
}
