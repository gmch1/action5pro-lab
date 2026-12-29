package main

import (
	"bytes"
	"camera-backup/archive"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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

// Expose only numeric stream properties, never tags, paths or probe errors.
type mediaDetails struct {
	Width, Height, SampleRate, Channels int
	Duration, FPS                       float64
}

func mediaInfo(ctx context.Context, r archive.Entry) (diagnostic, error) {
	f, err := openEntry(r)
	if err != nil {
		return diagnostic{}, err
	}
	defer f.Close()
	ext := strings.ToLower(filepath.Ext(r.Name))
	stream := "v:0"
	if ext == ".wav" {
		stream = "a:0"
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/ffprobe", "-v", "error", "-select_streams", stream,
		"-show_entries", "stream=width,height,duration,r_frame_rate,sample_rate,channels:format=duration", "-of", "json", "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{f}
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return diagnostic{}, ctx.Err()
	}
	if err == nil {
		if info := parseDetails(ext, raw); info != nil {
			return diagnostic{Message: "details", Media: info}, nil
		}
	}
	return diagnostic{Message: "no_details"}, nil
}

func parseDetails(ext string, raw []byte) *mediaDetails {
	var result struct {
		Streams []struct {
			Width, Height, Channels int
			Duration                string
			Rate                    string `json:"r_frame_rate"`
			SampleRate              string `json:"sample_rate"`
		}
		Format struct{ Duration string }
	}
	if json.Unmarshal(raw, &result) != nil || len(result.Streams) == 0 {
		return nil
	}
	stream := result.Streams[0]
	d := &mediaDetails{}
	if ext == ".wav" {
		rate, err := strconv.Atoi(stream.SampleRate)
		d.SampleRate = rate
		d.Channels = stream.Channels
		if err != nil || d.SampleRate <= 0 || d.Channels <= 0 {
			return nil
		}
	} else {
		d.Width, d.Height = stream.Width, stream.Height
		if d.Width <= 0 || d.Height <= 0 {
			return nil
		}
		switch ext {
		case ".jpg", ".jpeg", ".dng":
			// ffprobe supplies a nominal rate even for still images.
			return d
		}
		if n, m, ok := strings.Cut(stream.Rate, "/"); ok {
			num, numErr := strconv.Atoi(n)
			den, denErr := strconv.Atoi(m)
			if numErr == nil && denErr == nil && num > 0 && den > 0 {
				d.FPS = float64(num) / float64(den)
			}
		}
	}
	for _, s := range []string{stream.Duration, result.Format.Duration} {
		if n, err := strconv.ParseFloat(s, 64); err == nil && n > 0 && !math.IsInf(n, 0) {
			d.Duration = n
			break
		}
	}
	return d
}
