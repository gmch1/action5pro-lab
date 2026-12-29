package archive

import (
	"context"
	"errors"
	"github.com/hirochachacha/go-smb2"
	"io"
	"net"
	"os"
	"time"
)

var ErrAuth = errors.New("authentication failed")
var ErrShare = errors.New("share unavailable")
var ErrOffline = errors.New("NAS unreachable")

type remote struct{ *smb2.Share }

func (r remote) Open(path string) (File, error) { return r.Share.Open(path) }
func (r remote) CreateExclusive(path string) (Writer, error) {
	return r.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
}

// v1.1.0 uses FileRenameInformation with ReplaceIfExists=0. Do not swap out
// this dependency without checking its actual collision semantics.
func (r remote) RenameExclusive(a, b string) error { return r.Rename(a, b) }

func (r remote) Space(path string) (uint64, bool) {
	st, e := r.Statfs(path)
	if e != nil {
		return 0, false
	}
	// This SMB module exposes bytes/sector and sectors/allocation-unit.
	unit := st.BlockSize() * st.FragmentSize()
	if unit == 0 || st.AvailableBlockCount() > ^uint64(0)/unit {
		return 0, false
	}
	return st.AvailableBlockCount() * unit, true
}

type deadlineConn struct{ net.Conn }

func (c deadlineConn) Read(b []byte) (int, error) {
	c.SetReadDeadline(time.Now().Add(12 * time.Second))
	return c.Conn.Read(b)
}
func (c deadlineConn) Write(b []byte) (int, error) {
	c.SetWriteDeadline(time.Now().Add(12 * time.Second))
	return c.Conn.Write(b)
}

func WithSMB(ctx context.Context, addr, share, user, password string, fn func(Target) error) error {
	return withSession(ctx, addr, user, password, func(session *smb2.Session) error {
		tree, err := session.Mount(share)
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				return err
			}
			return errors.Join(ErrShare, err)
		}
		defer tree.Umount()
		return fn(remote{tree})
	})
}

func (r remote) Append(path string, offset int64) (Writer, error) {
	f, e := r.OpenFile(path, os.O_RDWR, 0)
	if e != nil {
		return nil, e
	}
	info, e := f.Stat()
	if e != nil || info.Size() != offset {
		f.Close()
		return nil, ErrVerify
	}
	if pos, e := f.Seek(offset, io.SeekStart); e != nil || pos != offset {
		f.Close()
		return nil, ErrVerify
	}
	return f, nil
}
func withSession(ctx context.Context, addr, user, password string, fn func(*smb2.Session) error) error {
	conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return errors.Join(ErrOffline, err)
	}
	defer conn.Close()
	// Give orderly cleanup a brief window. A stalled read must not hold a
	// preempted job indefinitely. Its pending journal survives for the next run.
	detach := context.AfterFunc(ctx, func() { time.AfterFunc(3*time.Second, func() { conn.Close() }) })
	defer detach()
	d := smb2.Dialer{Negotiator: smb2.Negotiator{RequireMessageSigning: true}, Initiator: &smb2.NTLMInitiator{User: user, Password: password}}
	session, err := d.DialContext(ctx, deadlineConn{conn})
	if err != nil {
		var r *smb2.ResponseError
		if errors.As(err, &r) && r.Code == 0xc000006d || errors.Is(err, os.ErrPermission) {
			return ErrAuth
		}
		return err
	}
	defer session.Logoff()
	return fn(session)
}
func Browse(ctx context.Context, addr, user, password, share, path string) (names []string, err error) {
	err = withSession(ctx, addr, user, password, func(s *smb2.Session) error {
		if share == "" {
			var e error
			names, e = s.ListSharenames()
			return e
		}
		tree, e := s.Mount(share)
		if e != nil {
			return ErrShare
		}
		defer tree.Umount()
		files, e := tree.ReadDir(path)
		if e != nil {
			return e
		}
		for _, v := range files {
			if v.IsDir() && v.Mode()&os.ModeSymlink == 0 {
				names = append(names, v.Name())
			}
		}
		return nil
	})
	return
}
