package archive

import (
	"context"
	"github.com/pkg/sftp"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// OpenSSH's local subsystem exercises actual SFTP packets, extensions and
// collision handling without a network listener or user credentials.
func TestOpenSSHSubsystem(t *testing.T) {
	var exe string
	for _, p := range []string{"/usr/libexec/openssh/sftp-server", "/usr/lib/openssh/sftp-server"} {
		if _, e := os.Stat(p); e == nil {
			exe = p
			break
		}
	}
	if exe == "" {
		t.Skip("OpenSSH sftp-server unavailable")
	}
	cmd := exec.Command(exe)
	in, e := cmd.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { in.Close(); cmd.Wait() }()
	client, e := sftp.NewClientPipe(out, in)
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "clip.mp4"), "original")
	target := sshTarget{client, dst}
	if e = Run(context.Background(), src, "media", target, func(Progress) {}); e != nil {
		t.Fatal(e)
	}
	w, e := target.CreateExclusive("media/partial")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Write([]byte("x")); e != nil {
		t.Fatal(e)
	}
	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	if w, e = target.Append("media/partial", 1); e != nil {
		t.Fatal(e)
	}
	if _, e = w.Write([]byte("y")); e != nil {
		t.Fatal(e)
	}
	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	if e = target.RenameExclusive("media/partial", "media/clip.mp4"); e == nil {
		t.Fatal("overwrote existing file")
	}
	b, e := os.ReadFile(filepath.Join(dst, "media/clip.mp4"))
	if e != nil || string(b) != "original" {
		t.Fatal("original changed")
	}
}
