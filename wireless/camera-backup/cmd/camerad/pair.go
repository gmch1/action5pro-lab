package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"

	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
)

type pairSession struct {
	stop       context.CancelFunc
	url, token string
}

func certificate(ip net.IP) (tls.Certificate, error) {
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return tls.Certificate{}, e
	}
	now := time.Now()
	cert := x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), IPAddresses: []net.IP{ip},
		NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, &cert, &cert, &key.PublicKey, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, e
}
func privateIP() net.IP {
	iface, e := net.InterfaceByName("wlan0")
	if e != nil {
		return nil
	}
	addrs, _ := iface.Addrs()
	for _, addr := range addrs {
		ip, _, err := net.ParseCIDR(addr.String())
		if err == nil && ip.To4() != nil && ip.IsPrivate() {
			return ip.To4()
		}
	}
	return nil
}
func (s Settings) redacted() Settings {
	s.Password = ""
	s.WiFiKey = ""
	s.MirrorPassword = ""
	s.NoticeURL = ""
	return s
}
func merge(old, next Settings) (Settings, error) {
	if next.Password == "" && old.Protocol == next.Protocol && old.Port == next.Port && old.Pin == next.Pin && old.Host == next.Host && old.User == next.User && old.Share == next.Share && old.SSID == next.SSID {
		next.Password = old.Password
	}
	if next.MirrorPassword == "" && next.MirrorHost != "" && next.MirrorHost == old.MirrorHost && next.MirrorShare == old.MirrorShare && next.MirrorUser == old.MirrorUser && next.MirrorSSID == old.MirrorSSID && next.SSID == old.SSID {
		next.MirrorPassword = old.MirrorPassword
	}
	if next.Notice != "" && next.Notice == old.Notice && next.NoticeURL == "" {
		next.NoticeURL = old.NoticeURL
	}
	if next.Notice == "" {
		next.Chat = ""
		next.NoticeURL = ""
	}
	if !next.Switch {
		next.WiFiKey = ""
	} else if next.WiFiKey == "" && old.SSID == next.SSID {
		next.WiFiKey = old.WiFiKey
	}
	return next, next.validate()
}
func (c *controller) handler(ctx, parent context.Context, p *pairSession) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src blob:; connect-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if "https://"+r.Host != p.url || ctx.Err() != nil {
			w.WriteHeader(403)
			return
		}
		if serveUI(w, r) {
			return
		}
		if r.URL.Path == "/pair" {
			c.exchange(p, w, r)
			return
		}
		overview := r.Method == "GET" && r.URL.Path == "/overview"
		if (!overview && r.URL.Path != "/settings" && r.URL.Path != "/manage") || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+p.token)) != 1 {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/manage" {
			c.manage(ctx, parent, p, w, r)
			return
		}
		var input Settings
		if r.Method == "POST" {
			if r.Header.Get("Origin") != p.url || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				w.WriteHeader(403)
				return
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
			dec.DisallowUnknownFields()
			if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
				w.WriteHeader(400)
				return
			}
		}
		c.mu.Lock()
		if c.pair != p || ctx.Err() != nil || (r.Method != "GET" && (c.cancel != nil || c.lanBusy)) {
			c.mu.Unlock()
			w.WriteHeader(409)
			return
		}
		current := c.cfg.Settings
		paused := c.pausedJob()
		if overview {
			// The phone receives no job IDs, credential fields, profile revisions or full paths.
			type entry struct {
				totals
				At, Duration         int64
				Count                int
				Phase, Trigger, File string
				Current              bool
			}
			rows := make([]entry, 0, len(c.history))
			for _, v := range c.history {
				name := ""
				if v.FailedFile != "" {
					name = filepath.Base(v.FailedFile)
				}
				rows = append(rows, entry{v.totals, v.At, v.Duration, v.Count, v.Phase, v.Trigger, name, v.Revision == c.cfg.Revision})
			}
			remaining := 180
			if end, ok := ctx.Deadline(); ok {
				remaining = max(0, int(time.Until(end).Seconds()))
			}
			view := struct {
				Dashboard dashboard
				History   []entry
				Remaining int
				Paused    bool
			}{c.dash, rows, remaining, paused}
			c.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(view)
			return
		}
		if r.Method == "POST" && paused {
			c.mu.Unlock()
			w.WriteHeader(409)
			return
		}
		if r.Method == "GET" {
			w.Header().Set("X-Settings-Version", c.settingsKey)
			c.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(current.redacted())
			return
		}
		if r.Method != "POST" {
			c.mu.Unlock()
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("X-Settings-Version") != c.settingsKey {
			c.mu.Unlock()
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		if c.cfg.denied(input.SSID) {
			c.mu.Unlock()
			w.WriteHeader(http.StatusLocked)
			return
		}
		candidate, e := merge(current, input)
		if e != nil {
			c.mu.Unlock()
			w.WriteHeader(400)
			return
		}
		// Respond before the phone leaves the camera AP. Commit only after the actual probe.
		c.pair = nil
		p.stop()
		if !c.begin(parent, "configure", c.setupDelay, &candidate) {
			c.mu.Unlock()
			w.WriteHeader(409)
			return
		}
		c.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	})
}

func (c *controller) openPair(parent context.Context) {
	ip := privateIP()
	if ip == nil {
		c.current = progress{phase: "network"}
		return
	}
	cert, e := certificate(ip)
	if e != nil {
		c.current = progress{phase: "failed"}
		return
	}
	listener, e := net.Listen("tcp4", net.JoinHostPort(ip.String(), "9443"))
	if e != nil {
		c.current = progress{phase: "failed"}
		return
	}
	var key [18]byte
	if _, e = rand.Read(key[:]); e != nil {
		listener.Close()
		return
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	pair := &pairSession{cancel, "https://" + listener.Addr().String(), base64.RawURLEncoding.EncodeToString(key[:])}
	qr, e := qrcode.New(pair.url+"/#"+pair.token, qrcode.Medium)
	if e != nil {
		listener.Close()
		cancel()
		return
	}
	matrix := qr.Bitmap()
	fp := sha256.Sum256(cert.Certificate[0])
	var buf strings.Builder
	fmt.Fprintf(&buf, "%d %X\n", len(matrix), fp[:6])
	for _, row := range matrix {
		for _, pixel := range row {
			if pixel {
				buf.WriteByte('1')
			} else {
				buf.WriteByte('0')
			}
		}
	}
	number, e := rand.Int(rand.Reader, big.NewInt(100000000))
	if e != nil {
		listener.Close()
		cancel()
		return
	}
	code := fmt.Sprintf("%08d", number.Int64())
	fmt.Fprintf(&buf, "\n%s %s\n", listener.Addr().String(), code)
	path := runtimeDir + "/pair"
	if len(matrix) > 57 || os.WriteFile(path+".tmp", []byte(buf.String()), 0600) != nil || os.Rename(path+".tmp", path) != nil {
		listener.Close()
		cancel()
		c.current = progress{phase: "failed"}
		return
	}
	before := c.current
	c.showingQR = false
	c.controlKey = id()
	c.ticket = ticket{}
	c.clipStatus = ""
	c.clipOwner = ""
	c.report = diagnostic{}
	c.reportID = ""
	c.settingsKey = id()
	c.desktopCode = code
	c.attempts = 0
	c.pair = pair
	c.current = progress{phase: "pairing"}
	srv := http.Server{Handler: c.handler(ctx, parent, pair), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 8 * time.Second, MaxHeaderBytes: 4096, ErrorLog: log.New(io.Discard, "", 0)}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		go func() {
			if err := srv.Serve(tls.NewListener(listener, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}})); !errors.Is(err, http.ErrServerClosed) {
				cancel()
			}
		}()
		<-ctx.Done()
		deadline, end := context.WithTimeout(context.Background(), 2*time.Second)
		defer end()
		srv.Shutdown(deadline)
		srv.Close()
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.pair == nil || c.pair == pair {
			c.desktopCode = ""
			c.ticket = ticket{}
			os.Remove(path)
		}
		if c.pair == pair {
			c.pair = nil
			if c.current.phase == "pairing" {
				c.current = before
			}
		}
	}()
}
