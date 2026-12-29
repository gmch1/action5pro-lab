package main

import (
	"camera-backup/archive"
	"context"
	"errors"
	"testing"
)

func TestNetworkLifecycle(t *testing.T) {
	for _, scenario := range []string{"reuse", "offline", "cancel", "link_wrong", "restore", "ok", "disabled"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			joins, restores, works := 0, 0, 0
			ops := networkOps{
				online: func(context.Context, string) bool {
					return scenario == "reuse" || joins > 0 && scenario != "link_wrong"
				},
				switchTo: func(context.Context, string, Settings) error {
					joins++
					switch scenario {
					case "cancel":
						cancel()
						return ctx.Err()
					case "offline":
						return errNetwork
					}
					return nil
				},
				recover: func() error {
					restores++
					if scenario == "restore" && restores == 2 {
						return errRestore
					}
					return nil
				},
			}
			err := ops.run(ctx, Settings{Switch: scenario != "disabled"}, func(archive.Progress) {}, func() error { works++; return nil })
			want := map[string]error{"restore": errRestore, "cancel": context.Canceled, "offline": errNetwork, "link_wrong": errNetwork, "disabled": errNetwork}[scenario]
			if !errors.Is(err, want) {
				t.Fatalf("got %v", err)
			}
			if restores != joins+1 || joins > 1 || ((scenario == "reuse" || scenario == "disabled") != (joins == 0)) {
				t.Fatal("unbalanced recovery")
			}
			if (works == 1) != (scenario == "ok" || scenario == "reuse" || scenario == "restore") {
				t.Fatal("unexpected copy")
			}
		})
	}
}
