package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Only the private, local Unix socket accepts maintenance commands. Never
// forward them from the paired HTTP API. c.mu serializes admission with jobs.
type maintenanceState struct {
	service, probing, leased, inPlace bool
	release, fault                    string
}

func (c *controller) inhibited() bool {
	return c.probing || c.leased || (c.service && transactionPending(c.dir))
}

func (c *controller) occupied() bool {
	return c.cancel != nil || c.wifiBusy() || c.lanBusy || c.pair != nil || c.ssh.busy ||
		c.clipStop != nil || !c.powerAt.IsZero() || !c.retryAt.IsZero() || c.resume
}

// This contains no user config, tokens, paths, network names or history.
func (c *controller) health() string {
	data, _ := json.Marshal(map[string]any{
		"protocol": 1, "pid": os.Getpid(), "release": c.release, "service": c.service,
		"phase": c.current.phase, "pending": c.probing, "busy": c.occupied() || c.leased,
		"fault": c.fault,
	})
	return string(data) + "\n"
}

// The connection is the lease. An unresponsive/dead installer cannot leave
// maintenance mode set forever. The persistent transaction is a separate gate
// for the new process that starts while an upgrade is still being verified.
func (c *controller) lease(ctx context.Context, conn net.Conn, ttl time.Duration) {
	defer conn.Close()
	c.mu.Lock()
	if !c.service || c.lab || c.inhibited() || c.occupied() || ctx.Err() != nil {
		c.mu.Unlock()
		io.WriteString(conn, "busy\n")
		return
	}
	c.leased = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.leased = false
		c.mu.Unlock()
	}()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	r := bufio.NewReaderSize(conn, 32)
	for {
		if conn.SetDeadline(time.Now().Add(ttl)) != nil {
			return
		}
		if _, err := io.WriteString(conn, "ready\n"); err != nil {
			return
		}
		line, err := r.ReadSlice('\n')
		if err != nil || string(line) != "renew\n" {
			return
		}
	}
}

// An upgrade does not represent another power connection or a new boot.
// Suppress the initial plug cycle and auto-join without disabling later events.
func inPlaceUpdate(dir, boot string) bool {
	var tx struct {
		BootID string `json:"boot_id"`
		Before string `json:"before"`
		Action string `json:"action"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "transaction.json"))
	return err == nil && len(data) <= 65536 && json.Unmarshal(data, &tx) == nil &&
		boot != "" && tx.BootID == boot && tx.Action == "install" && tx.Before != ""
}

func transactionPending(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, "transaction.json"))
	return !os.IsNotExist(err)
}

// Configuration and status may be read during probe. No timers, network
// transitions, recording, uploads or shutdown decisions before commit.
func (c *controller) startJobs(ctx context.Context) {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for transactionPending(c.dir) {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
	if ctx.Err() != nil {
		return
	}
	c.mu.Lock()
	c.probing = false
	c.mu.Unlock()
	go c.previews(ctx)
	go c.schedule(ctx)
	if !c.inPlace {
		go c.autoJoin(ctx)
	}
	go c.watchSSH(ctx)
}
