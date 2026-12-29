package archive

import (
	"context"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"net"
	"os"
	"path"
	"strings"
	"time"
)

type sshTarget struct {
	client *sftp.Client
	root   string
}

func WithSFTP(ctx context.Context, addr, root, user, password, pin string, fn func(Target) error) error {
	conn, e := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", addr)
	if e != nil {
		return ErrOffline
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	cfg := &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.Password(password)}, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if !strings.HasPrefix(pin, "SHA256:") || ssh.FingerprintSHA256(k) != pin {
			return ErrAuth
		}
		return nil
	}}
	c, ch, req, e := ssh.NewClientConn(deadlineConn{conn}, addr, cfg)
	if e != nil {
		return ErrAuth
	}
	client := ssh.NewClient(c, ch, req)
	defer client.Close()
	s, e := sftp.NewClient(client)
	if e != nil {
		return e
	}
	defer s.Close()
	return fn(sshTarget{s, root})
}
func (t sshTarget) Open(n string) (File, error) { return t.client.Open(path.Join(t.root, n)) }
func (t sshTarget) CreateExclusive(n string) (Writer, error) {
	return t.client.OpenFile(path.Join(t.root, n), os.O_WRONLY|os.O_EXCL|os.O_CREATE)
}
func (t sshTarget) Append(n string, offset int64) (Writer, error) {
	f, e := t.client.OpenFile(path.Join(t.root, n), os.O_WRONLY)
	if e != nil {
		return nil, e
	}
	st, e := f.Stat()
	if e != nil || st.Size() != offset {
		f.Close()
		return nil, ErrVerify
	}
	pos, e := f.Seek(offset, 0)
	if e != nil || pos != offset {
		f.Close()
		return nil, ErrVerify
	}
	return f, nil
}
func (t sshTarget) MkdirAll(n string, _ os.FileMode) error {
	return t.client.MkdirAll(path.Join(t.root, n))
}
func (t sshTarget) RenameExclusive(a, b string) error {
	if e := t.client.Link(path.Join(t.root, a), path.Join(t.root, b)); e != nil {
		return e
	}
	return t.Remove(a)
}
func (t sshTarget) Remove(n string) error { return t.client.Remove(path.Join(t.root, n)) }
