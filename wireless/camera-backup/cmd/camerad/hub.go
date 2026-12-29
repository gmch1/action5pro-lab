package main

import (
	"context"
	"fmt"
)

// The panel needs only connection state and a pending count. It never polls
// the file catalog or the backup history.
func (c *controller) hub(ctx context.Context) string {
	c.refreshWifi(ctx)
	flags := 0
	for i, v := range []bool{c.cfg.validate() == nil, auditing(c.displayTrigger()), c.cfg.After == "off", c.lanBusy || c.wifiBusy(), c.ssh.state == "on", c.wifi.mode == "sta" && c.wifi.ip != "-", c.wifi.mode == "ap"} {
		if v {
			flags |= 1 << i
		}
	}
	pending := -1
	if c.dash.Scanned {
		pending = c.dash.Pending
	}
	return fmt.Sprintf("W1 hub - idle\n485542 %d 0 %d\n.\n", pending, flags)
}
