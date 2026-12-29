package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStaticUIAndDesktopCode(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	p := &pairSession{stop, "https://camera", "private-test-token"}
	c := controller{pair: p, desktopCode: "00001234"}
	h := c.handler(ctx, ctx, p)
	call := func(method, path, origin, code string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, p.url+path, strings.NewReader(`{"Code":"`+code+`"}`))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/", "/en"} {
		w := call("GET", path, "", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "/_next/static/") || strings.Contains(w.Body.String(), p.token) || strings.Contains(w.Body.String(), c.desktopCode) {
			t.Fatal(path, w.Code)
		}
	}
	if call("POST", "/pair", "https://other", c.desktopCode).Code != 403 {
		t.Fatal("origin")
	}
	if call("POST", "/pair", p.url, "bad").Code != 403 {
		t.Fatal("bad code")
	}
	w := call("POST", "/pair", p.url, "00001234")
	if w.Code != 200 || !strings.Contains(w.Body.String(), p.token) {
		t.Fatal(w.Code)
	}
	if call("POST", "/pair", p.url, "00001234").Code != 429 {
		t.Fatal("reused")
	}
	c.attempts = 5
	c.desktopCode = "33332222"
	if call("POST", "/pair", p.url, c.desktopCode).Code != 429 {
		t.Fatal("attempt limit")
	}
	stop()
	if call("POST", "/pair", p.url, c.desktopCode).Code != 403 {
		t.Fatal("expired")
	}
}
