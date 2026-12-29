package main

import (
	"bytes"
	"camera-backup/archive"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Strictly use an already inventoried regular file. No client-supplied path is accepted.
func openEntry(r archive.Entry) (*os.File, error) {
	fd, e := syscall.Open(r.Source, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), r.Source)
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() != r.Size || st.ModTime().Unix() != r.Modified {
		f.Close()
		return nil, archive.ErrChanged
	}
	return f, nil
}
func thumbnail(parent context.Context, r archive.Entry) ([]byte, error) {
	switch strings.ToLower(filepath.Ext(r.Name)) {
	case ".mp4", ".mov", ".lrf", ".jpg", ".jpeg":
	default:
		return nil, errStorage
	}
	f, e := openEntry(r)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	ctx, stop := context.WithTimeout(parent, 6*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, "/usr/bin/gst-launch-1.0", "-q", "filesrc", "location=/proc/self/fd/3", "!", "decodebin", "!", "videoconvert", "!", "videoscale", "!", "video/x-raw,width=320,pixel-aspect-ratio=1/1", "!", "jpegenc", "quality=75", "snapshot=true", "!", "fdsink", "fd=1")
	cmd.ExtraFiles = []*os.File{f}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	data, e := io.ReadAll(io.LimitReader(out, 256<<10))
	if len(data) >= 256<<10 {
		stop()
	}
	if cmd.Wait() != nil || e != nil || !bytes.HasPrefix(data, []byte{255, 216}) || !bytes.HasSuffix(data, []byte{255, 217}) {
		return nil, errStorage
	}
	return data, nil
}
