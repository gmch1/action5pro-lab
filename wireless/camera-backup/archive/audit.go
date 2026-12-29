package archive

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
)

type rateKey struct{}

// Never create directories, recover partials or repair files during a read-only audit.
func audit(ctx context.Context, src []Source, p snapshot, base string, opt Options, t Target, notify func(Progress)) error {
	report := p.summary(nil)
	report.Pending, report.PendingBytes = 0, 0
	stats := Progress{Phase: "recheck", Count: len(p.files), Total: p.size * 3}
	var done int64
	for i, x := range p.files {
		stats.Index = i + 1
		stats.Name = x.rel
		notify(stats)
		sum, err := local(ctx, x)
		if err != nil {
			return err
		}
		name := filepath.Join(base, x.rel)
		check := func(path string) error {
			var prior int64
			return verify(ctx, t, path, x, sum, func(n int64) {
				stats.Bytes = done + 3*n
				stats.Wire += n - prior
				prior = n
				notify(stats)
			})
		}
		err = check(name)
		if opt.KeepBoth && (errors.Is(err, ErrVerify) || errors.Is(err, fs.ErrNotExist)) {
			orig := err
			err = check(filepath.Join(filepath.Dir(name), fmt.Sprintf("%x%s", sum, filepath.Ext(name))))
			if errors.Is(err, fs.ErrNotExist) {
				err = orig
			}
		}
		row := &report.Entries[i]
		row.Digest = fmt.Sprintf("%x", sum)
		switch {
		case err == nil:
			row.State = "verified"
			stats.Verified++
			stats.Existing++
		case errors.Is(err, fs.ErrNotExist):
			row.State = "missing"
		case errors.Is(err, ErrVerify):
			row.State = "mismatch"
		default:
			return err
		}
		if err != nil {
			delete(report.Stamps, row.ID)
			report.Pending++
			report.PendingBytes += row.Size
		}
		done += 3 * x.info.Size()
		stats.Bytes = done
		notify(stats)
	}
	q, err := collect(ctx, src, opt)
	if err != nil {
		return err
	}
	if len(q.files) != len(p.files) {
		return ErrChanged
	}
	for i, v := range p.volumes {
		if q.volumes[i] != v {
			return ErrChanged
		}
	}
	for i, x := range p.files {
		if x.rel != q.files[i].rel || !unchanged(x.info, q.files[i].info) {
			return ErrChanged
		}
	}
	stats.Name = ""
	stats.Snapshot = &report
	notify(stats)
	if report.Pending != 0 {
		return ErrVerify
	}
	return ctx.Err()
}
