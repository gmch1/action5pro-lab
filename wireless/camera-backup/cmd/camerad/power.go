package main

import (
	"bufio"
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
)

var errPower = errors.New("power session failed")

// The helper owns a bounded SysMode lease and a read-only camera handle.
// Success requires a final idle check, release and clean child exit.
func withPower(parent context.Context, cmd *exec.Cmd, work func(context.Context) error) error {
	input, err := cmd.StdinPipe()
	if err != nil {
		return errPower
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		return errPower
	}
	defer output.Close()
	if cmd.Start() != nil {
		return errPower
	}
	ready := make(chan struct{}, 1)
	busy := make(chan struct{})
	alive := make(chan struct{}, 1)
	finished := make(chan error, 1)
	go func() {
		scan := bufio.NewScanner(output)
		preempted := false
		for scan.Scan() {
			switch scan.Text() {
			case "READY":
				select {
				case ready <- struct{}{}:
				default:
				}
			case "BUSY":
				if !preempted {
					preempted = true
					close(busy)
				}
			case "IDLE":
				select {
				case alive <- struct{}{}:
				default:
				}
			}
		}
		if e := cmd.Wait(); e != nil || scan.Err() != nil {
			finished <- errPower
		} else if preempted {
			finished <- errors.Join(errUnsafe, errShooting)
		} else {
			finished <- nil
		}
	}()
	stop := func() error {
		input.Close()
		select {
		case e := <-finished:
			return e
		case <-time.After(4 * time.Second):
			cmd.Process.Kill()
			<-finished
			return errPower
		}
	}
	unexpected := func(e error) error {
		if e != nil {
			return e
		}
		return errPower
	}
	select {
	case <-ready:
	case e := <-finished:
		return unexpected(e)
	case <-time.After(5 * time.Second):
		stop()
		return errPower
	case <-busy:
		return unexpected(stop())
	case <-parent.Done():
		if e := stop(); e != nil {
			return e
		}
		return parent.Err()
	}
	// A failed close or cleanup can accompany cancellation. Do not hide
	// that error behind a reassuring "deferred" result.
	combine := func(workErr, guardErr error) error {
		if errors.Is(workErr, errRestore) {
			return errRestore
		}
		if guardErr == nil {
			return workErr
		}
		if workErr != nil && workErr != context.Canceled {
			return errPower
		}
		return guardErr
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- work(ctx) }()
	for {
		select {
		case <-alive:
			continue
		case <-busy:
			cancel()
			e := stop()
			return combine(<-result, unexpected(e))
		case <-time.After(2 * time.Second):
			cancel()
			stop()
			<-result
			return errPower
		case e := <-finished:
			cancel()
			return combine(<-result, unexpected(e))
		case e := <-result:
			return combine(e, stop())
		}
	}
}

func powerCommand() *exec.Cmd {
	cmd := exec.Command("/usr/bin/python3", "-I", "-B", "-u", "/run/ac204-nas-ui/power.py")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	return cmd
}
