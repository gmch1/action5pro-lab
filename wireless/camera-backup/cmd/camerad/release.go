package main

import (
	"camera-backup/archive"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// File release has no scheduled or socket entry point. The phone must request
// a new readback and explicitly confirm the same file within the same session.
type ticket struct {
	pair                  *pairSession
	file                  archive.Entry
	revision, code, owner string
	expires               time.Time
}

func (c *controller) canPrepareRelease() bool {
	return c.pair != nil && !c.lab && !c.pausedJob() && c.last.Phase == "verified" &&
		c.last.Trigger == "audit" && c.last.Revision == c.cfg.Revision && c.cfg.validate() == nil
}

func (c *controller) prepareRelease(parent context.Context, idKey, owner string) bool {
	if owner == "" || !c.canPrepareRelease() {
		return false
	}
	var selected archive.Entry
	for _, r := range c.catalog {
		if r.ID == idKey && r.State == "verified" {
			selected = r
			break
		}
	}
	if selected.ID == "" {
		return false
	}
	cfg, pair := c.cfg.clone(), c.pair
	c.ticket = ticket{}
	c.powerAt = time.Time{}
	c.background(parent, func(ctx context.Context) (diagnostic, error) {
		var verified archive.Entry
		err := backup(ctx, cfg, c.dir, false, "audit", []string{idKey}, func(p archive.Progress) {
			if p.Snapshot != nil && len(p.Snapshot.Entries) == 1 {
				verified = p.Snapshot.Entries[0]
			}
		})
		if err != nil {
			return diagnostic{}, err
		}
		if verified.ID != idKey || verified.Source != selected.Source || verified.Digest == "" {
			return diagnostic{}, archive.ErrChanged
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.pair != pair || c.cfg.Revision != cfg.Revision {
			return diagnostic{}, errConfig
		}
		c.ticket = ticket{pair: pair, file: verified, revision: cfg.Revision, code: id(), owner: owner, expires: time.Now().Add(30 * time.Second)}
		return diagnostic{Message: "confirmed_copy"}, nil
	})
	return true
}
func (c *controller) releaseOne(ctx context.Context, q request) bool {
	t := c.ticket
	if q.Client == "" || q.Client != t.owner {
		return false
	}
	if t.pair == nil || t.pair != c.pair || c.lab || c.cfg.Revision != t.revision || t.code != q.Key || t.file.ID != q.ID || q.Op != filepath.Base(t.file.Name) || time.Now().After(t.expires) {
		return false
	}
	c.ticket = ticket{}
	cfg := c.cfg.Settings
	c.background(ctx, func(ctx context.Context) (diagnostic, error) {
		if e := readyFor(cfg); e != nil {
			return diagnostic{}, e
		}
		src, same, e := sources(ctx, cfg, false)
		if e != nil {
			return diagnostic{}, e
		}
		opt := options(cfg)
		opt.Keys = []string{t.file.ID}
		current, e := archive.Preview(ctx, src, opt, nil)
		if e != nil || len(current.Entries) != 1 || current.Entries[0].Source != t.file.Source {
			return diagnostic{}, archive.ErrChanged
		}
		err := withPower(ctx, powerCommand(), func(ctx context.Context) error {
			return removeVerified(ctx, t.file, func() bool { return same() && readyFor(cfg) == nil && time.Now().Before(t.expires) })
		})
		if err != nil {
			return diagnostic{}, err
		}
		c.refresh(ctx)
		return diagnostic{Message: "removed"}, nil
	})
	return true
}
func removeVerified(ctx context.Context, r archive.Entry, guard func() bool) error {
	f, e := openEntry(r)
	if e != nil {
		return e
	}
	defer f.Close()
	start, e := f.Stat()
	if e != nil {
		return e
	}
	h := sha256.New()
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, e = io.CopyN(h, f, 1<<20)
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != r.Digest || !guard() || ctx.Err() != nil {
		return archive.ErrChanged
	}
	end, e := os.Lstat(r.Source)
	if e != nil || !os.SameFile(start, end) || start.ModTime() != end.ModTime() || start.Size() != end.Size() {
		return archive.ErrChanged
	}
	return os.Remove(r.Source)
}
