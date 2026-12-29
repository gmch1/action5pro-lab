// Package archive copies closed camera media, never deleting a source or
// replacing a destination. A complete result requires a second inventory.
package archive

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ErrPaused   = errors.New("paused")
	ErrDiscard  = errors.New("discard")
	ErrChanged  = errors.New("source changed or not stable")
	ErrConflict = errors.New("destination conflict")
	ErrVerify   = errors.New("verification failed")
	ErrSpace    = errors.New("insufficient remote capacity")
	ErrEmpty    = errors.New("no selected media")
	valid       = regexp.MustCompile("^[\\pL\\pN_.() -]+$")
)

type File interface {
	io.Reader
	io.Closer
	Stat() (os.FileInfo, error)
}
type Writer interface {
	io.Writer
	io.Closer
	Sync() error
}
type Target interface {
	Open(string) (File, error)
	CreateExclusive(string) (Writer, error)
	MkdirAll(string, os.FileMode) error
	RenameExclusive(string, string) error
	Remove(string) error
}

// Optional: query quotas before creating a partial. Unsupported shares still
// have to pass the actual write, sync and full readback checks.
type Capacity interface{ Space(string) (uint64, bool) }

type Progress struct {
	Wire                         int64
	Phase                        string
	Index, Count                 int
	Bytes, Total                 int64
	Name                         string
	Sent, Offset                 int64
	Uploaded, Existing, Verified int
	Free                         uint64
	SpaceKnown                   bool
	Snapshot                     *Summary
}
type item struct {
	path, rel string
	info      os.FileInfo
}
type plan struct {
	files []item
	size  int64
}
type digest = [32]byte

type Source struct {
	Root, Folder string
	// Identity returns an opaque volume + mount identity, not a directory name.
	Identity func() (string, error)
}
type Options struct {
	// Invoked only after the final path and local file both passed verification.
	Confirmed func(string) error
	// Planned pins every file version in the original selection, even when
	// only some need transferring. A true value requests a remote check.
	Planned                    map[string]bool
	Flat                       bool
	Dashcam                    bool
	Keys                       []string
	Audit                      bool
	MBps                       int
	Photos, Sidecars, KeepBoth bool
	Since                      time.Time
	DateFolder                 string
}
type snapshot struct {
	plan
	volumes []string
}

func collect(ctx context.Context, sources []Source, options Options) (snapshot, error) {
	var all snapshot
	if len(sources) == 0 {
		return all, ErrChanged
	}
	selected := map[string]bool{}
	matched := 0
	for _, k := range options.Keys {
		selected[k] = true
	}
	for _, source := range sources {
		id := ""
		if source.Identity != nil {
			var err error
			id, err = source.Identity()
			if err != nil || id == "" {
				return all, ErrChanged
			}
		}
		all.volumes = append(all.volumes, id)
		p, err := inventory(ctx, source.Root, options)
		if err != nil {
			return all, err
		}
		for _, x := range p.files {
			x.rel = filepath.Join(source.Folder, x.rel)
			if len(options.Keys) > 0 || options.Planned != nil {
				k := x.stamp()
				if len(options.Keys) > 0 {
					if !selected[k] {
						continue
					}
					delete(selected, k)
				}
				if options.Planned != nil {
					pending, known := options.Planned[k]
					if !known {
						return all, ErrChanged
					}
					matched++
					if !pending {
						continue
					}
				}
			}
			all.size += x.info.Size()
			all.files = append(all.files, x)
		}
	}
	if options.Dashcam {
		// Loop recording can wrap the numeric filename sequence.
		sort.Slice(all.files, func(i, j int) bool {
			a, b := all.files[i], all.files[j]
			if a.info.ModTime().Equal(b.info.ModTime()) {
				return a.rel < b.rel
			}
			return a.info.ModTime().Before(b.info.ModTime())
		})
	}
	if len(selected) > 0 || matched != len(options.Planned) {
		return all, ErrChanged
	}
	return all, nil
}

const stableAge = 30 * time.Second

func inventory(ctx context.Context, root string, options Options) (plan, error) {
	var p plan
	now := time.Now()
	cutoff := now.Add(-stableAge)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return ErrChanged
		}
		if path == root && !d.IsDir() {
			return ErrChanged
		}
		if d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".mp4", ".mov", ".osv":
		case ".jpg", ".jpeg", ".dng":
			if !options.Photos {
				return nil
			}
		case ".lrf", ".wav":
			if !options.Sidecars {
				return nil
			}
		default:
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		for _, part := range strings.Split(rel, "/") {
			if !valid.MatchString(part) || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
				return ErrChanged
			}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 || info.ModTime().After(now) || (info.ModTime().After(cutoff) && (!options.Dashcam || options.Audit)) {
			return ErrChanged
		}
		if info.ModTime().Before(options.Since) {
			return nil
		}
		switch options.DateFolder {
		case "":
		case "day":
			rel = filepath.Join(info.ModTime().Format("2006-01-02"), rel)
		case "month":
			rel = filepath.Join(info.ModTime().Format("2006-01"), rel)
		default:
			return ErrChanged
		}
		p.files = append(p.files, item{path, rel, info})
		p.size += info.Size()
		return nil
	})
	return p, err
}

func unchanged(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime() == b.ModTime() && b.Mode().IsRegular()
}

// One buffer per serial job, shared by hashes, prefix checks and uploads.
type bufferKey struct{}

// Read exactly the advertised size. Some SMB servers fail signed reads past EOF.
func stream(ctx context.Context, src File, dst io.Writer, size int64, step func(int64)) (digest, error) {
	var sum digest
	h := sha256.New()
	buf, _ := ctx.Value(bufferKey{}).([]byte)
	if buf == nil {
		buf = make([]byte, min(size, 256<<10))
	}
	for left := size; left > 0; {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		n, err := io.ReadFull(src, buf[:min(left, int64(len(buf)))])
		if err != nil {
			return sum, err
		}
		if err = ctx.Err(); err != nil {
			return sum, err
		}
		if dst != nil {
			if rate, ok := ctx.Value(rateKey{}).(int); ok && rate > 0 {
				select {
				case <-ctx.Done():
					return sum, ctx.Err()
				case <-time.After(time.Duration(n) * time.Second / time.Duration(rate*1000000)):
				}
			}
			written, err := dst.Write(buf[:n])
			if err != nil {
				return sum, err
			}
			if written != n {
				return sum, io.ErrShortWrite
			}
		}
		h.Write(buf[:n])
		left -= int64(n)
		if step != nil {
			step(size - left)
		}
	}
	copy(sum[:], h.Sum(nil))
	return sum, ctx.Err()
}

func hash(ctx context.Context, f File, size int64, step func(int64)) (sum digest, err error) {
	defer func() {
		if e := f.Close(); e != nil {
			err = errors.Join(err, e)
		}
	}()
	before, err := f.Stat()
	if err != nil {
		return sum, err
	}
	if !before.Mode().IsRegular() || before.Size() != size {
		return sum, ErrVerify
	}
	sum, err = stream(ctx, f, nil, size, step)
	if err != nil {
		return sum, err
	}
	after, err := f.Stat()
	if err != nil {
		return sum, err
	}
	if after.Size() != size || !before.ModTime().Equal(after.ModTime()) {
		return sum, ErrVerify
	}
	return sum, nil
}

func local(ctx context.Context, x item) (digest, error) {
	f, err := os.Open(x.path)
	if err != nil {
		return digest{}, err
	}
	info, err := f.Stat()
	if err != nil || !unchanged(x.info, info) {
		f.Close()
		return digest{}, ErrChanged
	}
	return hash(ctx, f, x.info.Size(), nil)
}

func verify(ctx context.Context, t Target, name string, x item, want digest, step func(int64)) error {
	f, err := t.Open(name)
	if err != nil {
		return err
	}
	got, err := hash(ctx, f, x.info.Size(), step)
	if err != nil {
		return err
	}
	if got != want {
		return ErrVerify
	}
	return nil
}

// Resumable destinations can reopen only partials they exclusively created.
type Resumable interface {
	Prepare(string, [32]byte) (string, error)
	Append(string, int64) (Writer, error)
}

func prefixSize(ctx context.Context, t Target, tmp string, src *os.File, size int64) (int64, error) {
	f, err := t.Open(tmp)
	if err != nil {
		return 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return 0, err
	}
	n := info.Size()
	if n < 0 || n > size {
		f.Close()
		return 0, ErrVerify
	}
	remote, err := hash(ctx, f, n, nil)
	if err != nil {
		return 0, err
	}
	local, err := stream(ctx, src, nil, n, nil)
	if err != nil {
		return 0, err
	}
	if remote != local {
		return 0, ErrVerify
	}
	return n, nil
}

func copyOne(ctx context.Context, t Target, x item, name string, want digest, report func(string, int64)) (err error) {
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = t.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	if existing, e := t.Open(name); e == nil {
		got, e := hash(ctx, existing, x.info.Size(), func(n int64) { report("verify", n) })
		if errors.Is(e, ErrVerify) || e == nil && got != want {
			return ErrConflict
		}
		return e
	} else if !errors.Is(e, fs.ErrNotExist) {
		return e
	}
	src, err := os.Open(x.path)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil || !unchanged(x.info, info) {
		return ErrChanged
	}
	var tmp string
	var offset int64
	var out Writer
	resumable, canResume := t.(Resumable)
	if canResume {
		tmp, err = resumable.Prepare(name, want)
		if err != nil {
			return err
		}
		if tmp != "" {
			offset, err = prefixSize(ctx, t, tmp, src, x.info.Size())
			if errors.Is(err, ErrVerify) || errors.Is(err, fs.ErrNotExist) {
				if e := t.Remove(tmp); e != nil {
					return e
				}
				tmp = ""
				offset = 0
				if _, e := src.Seek(0, 0); e != nil {
					return e
				}
			} else if err != nil {
				return err
			}
		}
	}
	if q, ok := t.(Capacity); ok {
		if free, known := q.Space(filepath.Dir(name)); known && uint64(x.info.Size()-offset) > free {
			return ErrSpace
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if tmp == "" {
		var nonce [16]byte
		if _, err = rand.Read(nonce[:]); err != nil {
			return err
		}
		tmp = filepath.Join(filepath.Dir(name), fmt.Sprintf(".ac204-%x.partial", nonce))
		out, err = t.CreateExclusive(tmp)
	} else {
		out, err = resumable.Append(tmp, offset)
	}
	if err != nil {
		return err
	}
	report("offset", offset)
	defer func() {
		if err != nil {
			if canResume && !errors.Is(context.Cause(ctx), ErrDiscard) && !errors.Is(err, ErrVerify) && !errors.Is(err, ErrChanged) {
				return
			}
			if e := t.Remove(tmp); e != nil && !errors.Is(e, fs.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("cleanup: %w", e))
			}
		}
	}()
	_, err = stream(ctx, src, out, x.info.Size()-offset, func(n int64) { report("upload", offset+n) })
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	if err != nil {
		return err
	}

	if err = verify(ctx, t, tmp, x, want, func(n int64) { report("verify", n) }); err != nil {
		return err
	}
	if curr, e := local(ctx, x); e != nil || curr != want {
		if e != nil {
			return e
		}
		return ErrChanged
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return t.RenameExclusive(tmp, name)
}

// Run handles one immutable target prefix. A cancelled request may have committed
// a verified file before cancellation, but must never delete that file.
func Run(ctx context.Context, root, prefix string, t Target, notify func(Progress)) error {
	return RunSources(ctx, []Source{{Root: root}}, prefix, Options{}, t, notify)
}

func RunSources(ctx context.Context, sources []Source, prefix string, options Options, t Target, notify func(Progress)) error {
	p, err := collect(ctx, sources, options)
	if err != nil {
		return err
	}
	if len(p.files) == 0 {
		return ErrEmpty
	}
	ctx = context.WithValue(ctx, bufferKey{}, make([]byte, 256<<10))
	if options.Audit {
		return audit(ctx, sources, p, prefix, options, t, notify)
	}
	if options.MBps > 0 {
		ctx = context.WithValue(ctx, rateKey{}, options.MBps)
	}
	var done int64
	stats := Progress{Total: 3 * p.size, Count: len(p.files)}
	if cap, ok := t.(Capacity); ok {
		stats.Free, stats.SpaceKnown = cap.Space(prefix)
	}
	sums := make([]digest, len(p.files))
	names := make([]string, len(p.files))
	recheck := func(i int, x item) error {
		if err := verify(ctx, t, names[i], x, sums[i], func(n int64) {
			stats.Name = x.rel
			stats.Phase = "recheck"
			stats.Index = i + 1
			stats.Wire += max(0, done+n-stats.Bytes)
			stats.Bytes = done + n
			notify(stats)
		}); err != nil {
			return err
		}
		cur, e := local(ctx, x)
		if e != nil {
			return e
		}
		if cur != sums[i] {
			return ErrChanged
		}
		if options.Confirmed != nil {
			if err := options.Confirmed(x.stamp()); err != nil {
				return err
			}
		}
		stats.Verified++
		done += x.info.Size()
		return nil
	}
	for i, x := range p.files {
		start := stats.Sent
		uploaded := false
		var offset int64
		var previous int64
		var previousPhase string
		stats.Name = x.rel
		stats.Index = i + 1
		report := func(phase string, n int64) {
			if phase == "offset" {
				offset = n
				stats.Offset += n
				uploaded = true
				return
			}
			if phase != previousPhase {
				previous = 0
				previousPhase = phase
				if phase == "upload" {
					previous = offset
				}
			}
			stats.Wire += max(0, n-previous)
			previous = n
			if phase == "upload" {
				stats.Sent = start + n - offset
			}
			if phase == "verify" {
				n += x.info.Size()
			}
			stats.Bytes = max(stats.Bytes, done+n)
			stats.Phase = phase
			notify(stats)
		}
		report("scan", 0)
		// Inventory can include a just-closed segment. Keep the original
		// minimum age and validate its exact identity again in local().
		if options.Dashcam {
			if delay := time.Until(x.info.ModTime().Add(stableAge)); delay > 0 {
				if delay > stableAge {
					return ErrChanged
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(delay):
				}
			}
		}
		sums[i], err = local(ctx, x)
		if err != nil {
			return err
		}
		names[i] = options.destination(prefix, x.rel)
		err = copyOne(ctx, t, x, names[i], sums[i], report)
		if (options.Flat || options.KeepBoth) && errors.Is(err, ErrConflict) {
			names[i] = options.alternate(names[i], sums[i])
			err = copyOne(ctx, t, x, names[i], sums[i], report)
		}
		if err != nil {
			return err
		}
		if uploaded {
			stats.Uploaded++
		} else {
			stats.Existing++
		}
		done += 2 * x.info.Size()
		// Checkpoint each file before proceeding when resuming is supported.
		if options.Confirmed != nil {
			if e := recheck(i, x); e != nil {
				return e
			}
		}
	}
	if options.Confirmed == nil {
		for i, x := range p.files {
			if e := recheck(i, x); e != nil {
				return e
			}
		}
	}
	q, err := collect(ctx, sources, options)
	if err != nil {
		return err
	}
	for i, id := range p.volumes {
		if q.volumes[i] != id {
			return ErrChanged
		}
	}
	if len(q.files) != len(p.files) {
		return ErrChanged
	}
	for i, x := range p.files {
		if q.files[i].rel != x.rel || !unchanged(q.files[i].info, x.info) {
			return ErrChanged
		}
	}
	snapshot := q.summary(nil)
	for i := range snapshot.Entries {
		snapshot.Entries[i].Digest = fmt.Sprintf("%x", sums[i])
		snapshot.Entries[i].State = "verified"
	}
	snapshot.Pending = 0
	snapshot.PendingBytes = 0
	stats.Snapshot = &snapshot
	stats.Name = ""
	if cap, ok := t.(Capacity); ok {
		stats.Free, stats.SpaceKnown = cap.Space(prefix)
	}
	notify(stats)
	return ctx.Err()
}
