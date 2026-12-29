package main

import (
	"bytes"
	"context"
	"net"
	"os/exec"
	"strconv"
	"time"
)

type diagnostic struct {
	Message string
	Mbps    float64
	Names   []string
	Media   *mediaDetails `json:",omitempty"`
}

func (s Settings) inWindow(t time.Time) bool {
	a, b, h := s.StartHour, s.EndHour, t.Hour()
	if a == b {
		return true
	}
	if a < b {
		return h >= a && h < b
	}
	return h >= a || h < b
}
func wake(ctx context.Context, s Settings) {
	a, e := net.ParseMAC(s.WakeMAC)
	if e != nil || len(a) != 6 {
		return
	}
	iface, e := net.InterfaceByName("wlan0")
	if e != nil {
		return
	}
	addrs, _ := iface.Addrs()
	for _, v := range addrs {
		addr, ok := v.(*net.IPNet)
		if !ok || addr.IP.To4() == nil || !addr.Contains(net.ParseIP(s.Host)) {
			continue
		}
		dest := append(net.IP(nil), addr.IP.To4()...)
		for i := range dest {
			dest[i] |= ^addr.Mask[i]
		}
		conn, e := net.DialUDP("udp4", nil, &net.UDPAddr{IP: dest, Port: 9})
		if e != nil {
			return
		}
		_, e = conn.Write(append(bytes.Repeat([]byte{255}, 6), bytes.Repeat(a, 16)...))
		conn.Close()
		if e != nil {
			return
		}
		for i := 0; i < 12; i++ {
			d := net.Dialer{Timeout: time.Second}
			c, e := d.DialContext(ctx, "tcp", s.address())
			if e == nil {
				c.Close()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
		return
	}
}
func (c *controller) policyTick(ctx context.Context, now time.Time, powered bool) {
	busy := c.cancel != nil || c.lanBusy || c.wifiBusy()
	if !c.powerAt.IsZero() {
		if busy || c.showingQR || !powered || c.current.phase != "verified" || readyFor(c.cfg.Settings) != nil || c.dash.Pending != 0 || !c.dash.Scanned {
			c.powerAt = time.Time{}
		} else if !now.Before(c.powerAt) {
			c.powerAt = time.Time{}
			// Re-check the native camera state immediately before normal system shutdown.
			bounded, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			out, e := exec.CommandContext(bounded, "/usr/bin/python3", "-I", "-B", runtimeDir+"/camera_state.py").Output()
			if e == nil && bytes.Contains(out, []byte(`"state": [3, 0]`)) && readyFor(c.cfg.Settings) == nil {
				_ = exec.CommandContext(bounded, "systemctl", "--no-block", "poweroff").Run()
			}
		}
	}
	if !c.retryAt.IsZero() && powered && c.pair == nil && !busy && c.cfg.inWindow(now) && !now.Before(c.retryAt) && !c.last.Cancel && c.last.Revision == c.cfg.Revision {
		c.retries++
		c.begin(ctx, "retry", 5, nil)
	}
}
func battery() int { n, _ := strconv.Atoi(read("/sys/class/power_supply/battery/capacity")); return n }

// Bounded opt-in post-backup hold. Camera activity, unplugging, heat and a
// subsequent task always take priority over the hold.
func (c *controller) holdAwake(parent context.Context, s Settings) {
	ctx, stop := context.WithTimeout(parent, 5*time.Minute)
	c.awake = stop
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer stop()
		_ = withPower(ctx, powerCommand(), func(ctx context.Context) error {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-ticker.C:
					if readyFor(s) != nil {
						return errUnsafe
					}
				}
			}
		})
	}()
}
