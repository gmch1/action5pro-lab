package archive

import (
	"context"
	"crypto/sha256"
	"fmt"
)

// Stamps are for UI estimates only. Never authorize skipping a remote read.
type Entry struct {
	Digest          string `json:"-"`
	ID, Name, State string
	Size, Modified  int64
	Source          string `json:"-"`
}
type Summary struct {
	Entries            []Entry
	Files, Pending     int
	Size, PendingBytes int64
	Stamps             map[string]bool `json:"-"`
}

func (x item) stamp() string {
	key := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d", x.rel, x.info.Size(), x.info.ModTime().UnixNano())))
	return fmt.Sprintf("%x", key[:16])
}
func (p snapshot) summary(previous map[string]bool) Summary {
	s := Summary{Files: len(p.files), Size: p.size, Stamps: make(map[string]bool, len(p.files))}
	for _, x := range p.files {
		key := x.stamp()
		s.Stamps[key] = true
		state := "pending"
		if previous[key] {
			state = "verified"
		}
		s.Entries = append(s.Entries, Entry{"", key, x.rel, state, x.info.Size(), x.info.ModTime().Unix(), x.path})
		if !previous[key] {
			s.Pending++
			s.PendingBytes += x.info.Size()
		}
	}
	return s
}
func Preview(ctx context.Context, src []Source, opt Options, previous map[string]bool) (Summary, error) {
	p, err := collect(ctx, src, opt)
	if err != nil {
		return Summary{}, err
	}
	return p.summary(previous), nil
}
