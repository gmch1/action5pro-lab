package main

import (
	"camera-backup/archive"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseOnlyMatchingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.mp4")
	if e := os.WriteFile(p, []byte("abc"), 0600); e != nil {
		t.Fatal(e)
	}
	st, _ := os.Stat(p)
	r := archive.Entry{Source: p, Size: 3, Modified: st.ModTime().Unix(), Digest: "wrong"}
	yes := func() bool { return true }
	if removeVerified(context.Background(), r, yes) == nil {
		t.Fatal("digest ignored")
	}
	r.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte("abc")))
	if removeVerified(context.Background(), r, func() bool { return false }) == nil {
		t.Fatal("guard ignored")
	}
	if e := removeVerified(context.Background(), r, yes); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("not removed")
	}
}

func TestWebReleaseRequiresSuccessfulCurrentScopeAudit(t *testing.T) {
	c := controller{cfg: profile{Settings: sample(), Revision: "r"}, pair: &pairSession{}}
	for _, tc := range []struct {
		trigger, phase, rev string
		allowed             bool
	}{
		{"start", "verified", "r", false},
		{"auditcard", "verified", "r", false},
		{"audit", "verified", "old", false},
		{"audit", "mismatch", "r", false},
		{"audit", "verified", "r", true},
	} {
		c.last = record{Trigger: tc.trigger, Phase: tc.phase, Revision: tc.rev}
		if c.live(context.Background()).CanPrepareRelease != tc.allowed {
			t.Errorf("invalid eligibility for %+v", tc)
		}
	}
	c.pair = nil
	if c.canPrepareRelease() {
		t.Fatal("unpaired browser could initiate release")
	}
}
