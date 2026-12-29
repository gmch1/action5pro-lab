package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"camera-backup/archive"
)

// Exactly one outstanding partial can be owned by a serial transfer.
// Never remove a final path, a foreign revision, or another job's temporary file.
type partial struct{ Revision, Name, Destination, Digest string }
type tracked struct {
	archive.Target
	journal, revision, prefix, owned string
	base, dest, digest               string
}

var temporary = regexp.MustCompile("^[.]ac204-[a-f0-9]{32}[.]partial$")

func (t *tracked) allowed(name string) bool {
	return filepath.Clean(name) == name && strings.HasPrefix(name, t.prefix+"/") && !strings.Contains(name, "\\") && temporary.MatchString(filepath.Base(name))
}
func (t *tracked) clear() error {
	if err := os.Remove(t.journal); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errJournal
	}
	t.owned = ""
	return nil
}
func (t *tracked) recover() error {
	var m partial
	err := load(t.journal, &m)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || m.Revision != t.revision || !t.allowed(m.Name) {
		return errJournal
	}
	if err = t.Target.Remove(m.Name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return t.clear()
}
func (t *tracked) CreateExclusive(name string) (archive.Writer, error) {
	if t.owned != "" || !t.allowed(name) {
		return nil, errJournal
	}
	w, e := t.Target.CreateExclusive(name)
	if e != nil {
		return nil, e
	}
	t.owned = name
	if save(t.journal, partial{t.revision, name, t.dest, t.digest}) != nil {
		w.Close()
		_ = t.Target.Remove(name)
		return nil, errJournal
	}
	return w, nil
}
func (t *tracked) RenameExclusive(old, new string) error {
	if t.owned == "" || old != t.owned {
		return errJournal
	}
	if e := t.Target.RenameExclusive(old, new); e != nil {
		return e
	}
	return t.clear()
}
func (t *tracked) Remove(name string) error {
	if t.owned == "" || name != t.owned {
		return errJournal
	}
	if err := t.Target.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return t.clear()
}

func (t *tracked) Space(path string) (uint64, bool) {
	if q, ok := t.Target.(archive.Capacity); ok {
		return q.Space(path)
	}
	return 0, false
}

// One durable record per destination allows a later pass to reach the exact
// same partial even if other source files were added in front of it.
func (t *tracked) Prepare(name string, digest [32]byte) (string, error) {
	if t.owned != "" {
		return "", errJournal
	}
	if t.base == "" {
		t.base = t.journal
	}
	t.digest = fmt.Sprintf("%x", digest)
	t.dest = name
	key := sha256.Sum256([]byte(name))
	t.journal = fmt.Sprintf("%s-%x", t.base, key[:16])
	var p partial
	e := load(t.journal, &p)
	if errors.Is(e, fs.ErrNotExist) {
		return "", nil
	}
	if e != nil || !t.allowed(p.Name) || p.Revision != t.revision || p.Destination != name || filepath.Dir(p.Name) != filepath.Dir(name) {
		return "", errJournal
	}
	t.owned = p.Name
	if p.Digest != t.digest {
		return "", t.Remove(p.Name)
	}
	return p.Name, nil
}
func (t *tracked) Append(name string, offset int64) (archive.Writer, error) {
	if name == "" || name != t.owned {
		return nil, errJournal
	}
	w, ok := t.Target.(interface {
		Append(string, int64) (archive.Writer, error)
	})
	if !ok {
		return nil, errJournal
	}
	return w.Append(name, offset)
}

func (t *tracked) discard() error {
	entries, e := filepath.Glob(t.journal + "-*")
	if e != nil {
		return e
	}
	for _, name := range entries {
		var p partial
		if load(name, &p) != nil || !t.allowed(p.Name) || p.Revision != t.revision || filepath.Dir(p.Name) != filepath.Dir(p.Destination) {
			return errJournal
		}
		digest := sha256.Sum256([]byte(p.Destination))
		if name != fmt.Sprintf("%s-%x", t.journal, digest[:16]) {
			return errJournal
		}
		pending := *t
		pending.journal = name
		pending.owned = p.Name
		if e := pending.Remove(p.Name); e != nil {
			return e
		}
	}
	return nil
}
