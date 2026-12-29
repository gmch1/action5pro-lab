package archive

import (
	"context"
	"golang.org/x/net/webdav"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestDAVNoReplacement(t *testing.T) {
	srv := httptest.NewTLSServer(&webdav.Handler{FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()})
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	ctx := context.Background()
	target := davTarget{ctx, srv.Client(), *base, "user", "secret", map[string]bool{}}
	src := t.TempDir()
	write(t, filepath.Join(src, "one.mp4"), "abc")
	if err := Run(ctx, src, "media", target, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	w, _ := target.CreateExclusive("media/tmp")
	if _, e := w.Write([]byte("oops")); e != nil {
		t.Fatal(e)
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	if e := target.RenameExclusive("media/tmp", "media/one.mp4"); e == nil {
		t.Fatal("overwrite")
	}
	f, e := target.Open("media/one.mp4")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	b, e := io.ReadAll(f)
	if e != nil || string(b) != "abc" {
		t.Fatal(string(b), e)
	}
	if _, e = target.Open("none"); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
