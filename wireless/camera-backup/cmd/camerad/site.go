package main

import (
	"archive/zip"
	"bytes"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed site.zip
var site []byte
var web, _ = zip.NewReader(bytes.NewReader(site), int64(len(site)))

func serveUI(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != "GET" {
		return false
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	switch name {
	case "":
		name = "index.html"
	case "en":
		name = "en.html"
	default:
		if !strings.HasPrefix(name, "_next/static/") {
			return false
		}
	}
	if web == nil || !fs.ValidPath(name) {
		http.NotFound(w, r)
		return true
	}
	data, err := fs.ReadFile(web, name)
	if err != nil {
		http.NotFound(w, r)
		return true
	}
	mime := map[string]string{".js": "application/javascript; charset=utf-8", ".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".woff2": "font/woff2"}[path.Ext(name)]
	if mime == "" {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(data)
	return true
}

// A separate, single-use short code for desktops without a QR reader. The
// code is displayed only on the camera and dies with the pairing window.
func (c *controller) exchange(p *pairSession, w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != p.url || r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(403)
		return
	}
	var input struct{ Code string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128)).Decode(&input) != nil {
		w.WriteHeader(400)
		return
	}
	c.mu.Lock()
	if c.pair != p || c.desktopCode == "" || c.attempts >= 5 {
		c.mu.Unlock()
		w.WriteHeader(429)
		return
	}
	c.attempts++
	if subtle.ConstantTimeCompare([]byte(c.desktopCode), []byte(input.Code)) != 1 {
		c.mu.Unlock()
		w.WriteHeader(403)
		return
	}
	c.desktopCode = ""
	c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"Token": p.token})
}
