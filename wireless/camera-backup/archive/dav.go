package archive

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

type davTarget struct {
	ctx        context.Context
	client     *http.Client
	base       url.URL
	user, pass string
	owned      map[string]bool
}

func WithDAV(ctx context.Context, addr, base, user, pass string, fn func(Target) error) error {
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, e := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		if e != nil {
			return nil, e
		}
		return deadlineConn{c}, nil
	}, ResponseHeaderTimeout: 15 * time.Second, DisableCompression: true}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return fn(davTarget{ctx, client, url.URL{Scheme: "https", Host: addr, Path: base}, user, pass, map[string]bool{}})
}
func (t davTarget) url(n string) string {
	u := t.base
	u.Path = path.Join("/", u.Path, n)
	return u.String()
}
func (t davTarget) request(method, n string, body io.Reader, dest string) (*http.Response, error) {
	req, e := http.NewRequestWithContext(t.ctx, method, t.url(n), body)
	if e != nil {
		return nil, e
	}
	req.SetBasicAuth(t.user, t.pass)
	if method == "PUT" {
		req.Header.Set("If-None-Match", "*")
	}
	if method == "MOVE" {
		req.Header.Set("Destination", t.url(dest))
		req.Header.Set("Overwrite", "F")
	}
	r, e := t.client.Do(req)
	if e != nil {
		return nil, e
	}
	if r.StatusCode >= 200 && r.StatusCode < 300 && r.StatusCode != 207 {
		return r, nil
	}
	r.Body.Close()
	switch r.StatusCode {
	case 404:
		return nil, os.ErrNotExist
	case 401:
		return nil, ErrAuth
	case 403:
		return nil, os.ErrPermission
	case 405:
		if method == "MKCOL" {
			return nil, nil
		}
	case 412:
		return nil, ErrConflict
	case 507:
		return nil, ErrSpace
	}
	return nil, ErrShare
}
func (t davTarget) send(method, n string, body io.Reader, dest string) error {
	r, e := t.request(method, n, body, dest)
	if r != nil {
		r.Body.Close()
	}
	return e
}
func (t davTarget) MkdirAll(dir string, _ os.FileMode) error {
	folder := ""
	for _, part := range strings.Split(dir, "/") {
		folder = path.Join(folder, part)
		if e := t.send("MKCOL", folder, nil, ""); e != nil {
			return e
		}
	}
	return nil
}
func (t davTarget) RenameExclusive(a, b string) error { return t.send("MOVE", a, nil, b) }
func (t davTarget) Remove(n string) error {
	if !t.owned[n] {
		return nil
	}
	return t.send("DELETE", n, nil, "")
}

type davFile struct {
	io.ReadCloser
	info davInfo
}
type davInfo struct {
	name     string
	size     int64
	modified time.Time
}

func (i davInfo) Name() string               { return i.name }
func (i davInfo) Size() int64                { return i.size }
func (i davInfo) ModTime() time.Time         { return i.modified }
func (i davInfo) Mode() os.FileMode          { return 0600 }
func (i davInfo) Sys() any                   { return nil }
func (i davInfo) IsDir() bool                { return false }
func (f davFile) Stat() (os.FileInfo, error) { return f.info, nil }
func (t davTarget) Open(n string) (File, error) {
	r, e := t.request("GET", n, nil, "")
	if e != nil {
		return nil, e
	}
	m, _ := http.ParseTime(r.Header.Get("Last-Modified"))
	return davFile{r.Body, davInfo{n, r.ContentLength, m}}, nil
}

type davWriter struct {
	*io.PipeWriter
	done chan error
	err  error
}

func (w *davWriter) Sync() error {
	if w.done != nil {
		w.PipeWriter.Close()
		w.err = <-w.done
		w.done = nil
	}
	return w.err
}
func (w *davWriter) Close() error { return w.Sync() }
func (t davTarget) CreateExclusive(n string) (Writer, error) {
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		e := t.send("PUT", n, reader, "")
		if e == nil {
			t.owned[n] = true
		}
		reader.CloseWithError(e)
		done <- e
	}()
	return &davWriter{writer, done, nil}, nil
}
