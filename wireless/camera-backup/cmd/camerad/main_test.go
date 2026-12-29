package main

import (
	"camera-backup/archive"
	"context"
	"errors"
	"testing"
)

func TestCancellationWaits(t *testing.T) {
	pending := make(chan struct{})
	started := make(chan struct{})
	finish := make(chan struct{})
	c := controller{work: func(ctx context.Context, report func(archive.Progress)) error {
		close(started)
		<-ctx.Done()
		report(archive.Progress{Phase: "verify", Total: 12, Bytes: 7})
		close(pending)
		<-finish
		return ctx.Err()
	}}
	ctx := context.Background()
	c.handle(ctx, "start")
	<-started
	c.handle(ctx, "cancel")
	<-pending
	if v := c.handle(ctx, "start"); v != "v1 stopping 0 0 0 false\n" {
		t.Fatal(v)
	}
	close(finish)
	c.wg.Wait()
	if v := c.handle(ctx, "status"); v != "v1 cancelled 0 0 0 false\n" {
		t.Fatal(v)
	}
}
func TestResults(t *testing.T) {
	for _, r := range []struct {
		err   error
		phase string
	}{
		{nil, "verified"}, {archive.ErrVerify, "mismatch"}, {archive.ErrChanged, "changed"},
		{archive.ErrConflict, "conflict"}, {archive.ErrEmpty, "empty"},
		{errUnsafe, "deferred"}, {errors.Join(context.Canceled, errors.New("cleanup")), "failed"}} {
		c := controller{work: func(ctx context.Context, report func(archive.Progress)) error { return r.err }}
		c.handle(context.Background(), "start")
		c.wg.Wait()
		if c.current.phase != r.phase {
			t.Errorf("got %s", c.current.phase)
		}
	}
}
