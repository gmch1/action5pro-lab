package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSimplePanel(t *testing.T) {
	c := controller{cfg: profile{Settings: sample()}, wifi: wireless{last: time.Now()}, dash: dashboard{Scanned: true, Pending: 12}}
	ctx := context.Background()
	if got := c.handle(ctx, "tools home"); !strings.HasPrefix(got, "W1 hub - idle\n485542 12 0 1\n") {
		t.Fatal(got)
	}
	if got := c.handle(ctx, "tools status"); strings.Contains(got, "test-password") || strings.Contains(got, "746573742d70617373776f7264") {
		t.Fatal("password returned")
	}
	for _, op := range []string{"one stale", "auto-on", "sd-on"} {
		if !strings.Contains(c.handle(ctx, "tools "+op), "invalid") {
			t.Fatal(op)
		}
	}
}
