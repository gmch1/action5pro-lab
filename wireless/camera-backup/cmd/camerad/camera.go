package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type mediaSpace struct {
	Name        string
	Total, Free uint64
}

// Missing or ambiguous mount information must not look like internal-only media.
func storageMounts(raw string) ([]volume, error) {
	extra := false
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && strings.HasPrefix(fields[4], "/mnt/media_rw/") && fields[4] != store {
			if extra {
				return nil, errStorage
			}
			extra = true
		}
	}
	return volumes(raw, extra)
}
func mediaStorage() []mediaSpace {
	mounts, err := storageMounts(read("/proc/self/mountinfo"))
	if err != nil {
		return nil
	}
	var result []mediaSpace
	for i, m := range mounts {
		var st syscall.Statfs_t
		if syscall.Statfs(m.mount, &st) != nil || st.Bsize <= 0 {
			return nil
		}
		name := "Internal"
		if i > 0 {
			name = "SD"
		}
		result = append(result, mediaSpace{name, st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize)})
	}
	return result
}

type cameraInfo struct {
	State [2]int
	Mode  int
}

func observeCamera(parent context.Context) (cameraInfo, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	var v cameraInfo
	raw, e := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-B", runtimeDir+"/camera_state.py").Output()
	if e != nil {
		return v, e
	}
	e = json.Unmarshal(raw, &v)
	return v, e
}

// Only the paired phone/desktop API can start this short, bounded session.
// The child owns start/stop. Closing stdin requests an early stop.
func (c *controller) record(parent context.Context, seconds int, owner string) bool {
	if owner == "" || (seconds != 5 && seconds != 10 && seconds != 15) || c.pair == nil || parent.Err() != nil || c.lab || c.cancel != nil || c.wifiBusy() || c.lanBusy || c.pausedJob() || !c.powerAt.IsZero() || readyFor(c.cfg.Settings) != nil {
		return false
	}
	media := mediaStorage()
	if len(media) != 1 || media[0].Name != "Internal" || media[0].Free < 1<<30 {
		return false
	}
	if deadline, ok := parent.Deadline(); !ok || time.Until(deadline) < time.Duration(seconds+10)*time.Second {
		return false
	}
	// Closing stdin normally stops the clip. Give the helper a bounded grace
	// period to confirm native finalization even when pairing expires.
	watchdog, disarm := context.WithTimeout(context.Background(), time.Duration(seconds+20)*time.Second)
	cmd := exec.CommandContext(watchdog, "/usr/bin/python3", "-I", "-B", runtimeDir+"/camera_state.py", "clip", strconv.Itoa(seconds))
	output, e := cmd.StdoutPipe()
	if e != nil {
		disarm()
		return false
	}
	pipe, e := cmd.StdinPipe()
	if e != nil {
		output.Close()
		disarm()
		return false
	}
	if e = cmd.Start(); e != nil {
		disarm()
		pipe.Close()
		return false
	}
	ctx, stop := context.WithTimeout(parent, time.Duration(seconds+5)*time.Second)
	c.lanBusy = true
	c.controlKey = id()
	c.ticket = ticket{}
	c.clipOwner = owner
	c.clipID = id()
	c.clipStop = stop
	c.clipStatus = "starting"
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer stop()
		defer disarm()
		closePipe := context.AfterFunc(ctx, func() { pipe.Close() })
		scanner := bufio.NewScanner(output)
		started := false
		for scanner.Scan() {
			if scanner.Text() == "RECORDING" {
				started = true
				c.mu.Lock()
				c.clipStatus = "recording"
				c.mu.Unlock()
			}
		}
		e := cmd.Wait()
		closePipe()
		pipe.Close()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.controlKey = id()
		c.clipID = ""
		c.clipStop = nil
		c.lanBusy = false
		c.clipStatus = "finished"
		if e != nil || !started || scanner.Err() != nil {
			c.clipStatus = "failed"
		}
	}()
	return true
}
