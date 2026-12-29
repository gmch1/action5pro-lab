package main

import (
	"context"
	"errors"
	"os/exec"
	"testing"
	"time"
)

func TestPower(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		run          bool
		want         error
	}{
		{"reject", "exit 1", false, errPower},
		{"ok", "echo READY; cat >/dev/null", true, nil},
		{"release", "echo READY; cat >/dev/null; exit 2", true, errPower},
		{"lost", "echo READY; sleep 0.1", true, errPower},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ran := false
			err := withPower(context.Background(), exec.Command("/bin/sh", "-c", tc.script), func(ctx context.Context) error {
				ran = true
				if tc.name == "lost" {
					select {
					case <-ctx.Done():
					case <-time.After(2 * time.Second):
						return errors.New("not interrupted")
					}
				}
				return nil
			})
			if ran != tc.run || !errors.Is(err, tc.want) {
				t.Fatalf("%v %v", ran, err)
			}
		})
	}
}
func TestDemoIsolation(t *testing.T) {
	for _, lab := range []bool{true, false} {
		c := controller{lab: lab}
		cmd := "demo"
		if lab {
			cmd = "start"
		}
		if c.handle(context.Background(), cmd) != "error\n" {
			t.Fatal("wrong scope accepted")
		}
	}
}

func TestRecordingGuard(t *testing.T) {
	for _, before := range []bool{true, false} {
		script := "echo BUSY"
		if !before {
			script = "echo READY; sleep 0.1; echo BUSY; cat >/dev/null"
		}
		started := false
		e := withPower(context.Background(), exec.Command("sh", "-c", script), func(ctx context.Context) error {
			started = true
			<-ctx.Done()
			return ctx.Err()
		})
		if started == before || !errors.Is(e, errUnsafe) {
			t.Fatalf("started=%v err=%v", started, e)
		}
	}
}

func TestPreemptCleanupFailure(t *testing.T) {
	cmd := exec.Command("sh", "-c", "echo READY; sleep 0.1; echo BUSY; cat >/dev/null")
	err := withPower(context.Background(), cmd, func(ctx context.Context) error {
		<-ctx.Done()
		return errors.Join(ctx.Err(), errors.New("temporary file cleanup failed"))
	})
	if err != errPower {
		t.Fatalf("cleanup failure hidden: %v", err)
	}
}
