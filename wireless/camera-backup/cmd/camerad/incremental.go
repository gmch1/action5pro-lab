package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"camera-backup/archive"
)

// A receipt describes a successful readback, not a claim about the NAS today.
// Use the actual route and destination(s), not a settings revision that also
// changes for unrelated preferences. Never put credentials in the ledger.
func receiptPath(dir string, s Settings, ssid string) string {
	type endpoint struct{ Protocol, Address, Share, Path, User, Pin string }
	targets := []endpoint{}
	for _, slot := range s.targetSlots(ssid) {
		v := s
		if slot == 1 {
			v = s.secondary()
		}
		targets = append(targets, endpoint{v.Protocol, v.address(), v.Share, v.base(), v.User, v.Pin})
	}
	data, _ := json.Marshal(targets)
	return filepath.Join(dir, fmt.Sprintf("verified-flat-%x.json", sha256.Sum256(data)))
}

type receipts struct {
	path   string
	stamps map[string]bool
	dirty  int
}

func loadReceipts(dir string, cfg profile, ssid string) *receipts {
	r := &receipts{path: receiptPath(dir, cfg.Settings, ssid)}
	e := loadLimited(r.path, &r.stamps, 32<<20)
	if errors.Is(e, os.ErrNotExist) {
		// Older flat-layout indexes are safe to import only for an unambiguous
		// destination at the same revision. A routed index didn't record its NAS.
		var old cache
		if cfg.MirrorSSID == "" && cfg.Revision != "" && loadLimited(filepath.Join(dir, "index.json"), &old, 4<<20) == nil && old.Flat && old.Revision == cfg.Revision {
			r.stamps = old.Stamps
		}
		r.dirty = 1
	} else if e != nil {
		// An unreadable cache cannot prove a file was copied. Rebuild it by
		// verification instead of blocking an explicit audit or skipping media.
		r.stamps = nil
		r.dirty = 1
	}
	if r.stamps == nil {
		r.stamps = map[string]bool{}
	}
	return r
}

func (r *receipts) flush() error {
	if r.dirty == 0 {
		return nil
	}
	if save(r.path, r.stamps) != nil {
		return errJournal
	}
	r.dirty = 0
	return nil
}
func (r *receipts) confirm(id string) error {
	if !r.stamps[id] {
		r.stamps[id] = true
		r.dirty++
	}
	// Bound recovery work after a hard power loss without rewriting the
	// entire index for each one-minute clip.
	if r.dirty >= 64 {
		return r.flush()
	}
	return nil
}
func (r *receipts) reconcile(s *archive.Summary) {
	for _, v := range s.Entries {
		switch v.State {
		case "verified":
			if !r.stamps[v.ID] {
				r.stamps[v.ID] = true
				r.dirty++
			}
		case "missing", "mismatch":
			if r.stamps[v.ID] {
				delete(r.stamps, v.ID)
				r.dirty++
			}
		}
	}
}

// Preserve Keys as the user's selection. Both local inventories must still
// cover that scope, while only pending entries need a remote check.
func (r *receipts) plan(ctx context.Context, media []archive.Source, opt *archive.Options) (archive.Summary, error) {
	view, e := archive.Preview(ctx, media, *opt, r.stamps)
	if e != nil {
		return archive.Summary{}, e
	}
	if view.Pending == 0 {
		return view, nil
	}
	opt.Planned = make(map[string]bool, len(view.Entries))
	for _, v := range view.Entries {
		opt.Planned[v.ID] = v.State != "verified"
	}
	return view, nil
}

type transfer func(archive.Options, func(archive.Progress)) error

func incremental(ctx context.Context, dir string, cfg profile, ssid string, media []archive.Source, opt archive.Options, notify func(archive.Progress), run transfer) error {
	r := loadReceipts(dir, cfg, ssid)
	var e error
	var view archive.Summary
	if !opt.Audit {
		view, e = r.plan(ctx, media, &opt)
		if e != nil {
			return e
		}
		if view.Pending == 0 {
			if e = r.flush(); e != nil {
				return e
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			notify(archive.Progress{Phase: "empty", Snapshot: &view})
			return archive.ErrEmpty
		}
		// With two simultaneous targets, only their merged report is authoritative.
		if len(cfg.targetSlots(ssid)) == 1 {
			opt.Confirmed = r.confirm
		}
	}
	var final archive.Progress
	e = run(opt, func(p archive.Progress) {
		if p.Snapshot != nil {
			final = p
			return
		}
		notify(p)
	})
	if final.Snapshot != nil && (e == nil || opt.Audit && errors.Is(e, archive.ErrVerify)) {
		r.reconcile(final.Snapshot)
		if !opt.Audit {
			for i := range view.Entries {
				if !r.stamps[view.Entries[i].ID] {
					return errJournal
				}
				view.Entries[i].State = "verified"
			}
			view.Pending, view.PendingBytes = 0, 0
			final.Snapshot = &view
		}
		notify(final)
	}
	if err := r.flush(); err != nil {
		return err
	}
	return e
}
