package archive

import (
	"context"
	"github.com/willscott/go-nfs-client/nfs"
	"github.com/willscott/go-nfs-client/nfs/rpc"
	"github.com/willscott/go-nfs-client/nfs/xdr"
	"os"
	"path"
	"strings"
)

type nfsTarget struct {
	*nfs.Target
	auth rpc.Auth
}

func WithNFS(ctx context.Context, host, export string, uid, gid uint32, fn func(Target) error) error {
	m, e := nfs.DialMount(host, 0)
	if e != nil {
		return ErrOffline
	}
	defer m.Close()
	auth := rpc.NewAuthUnix("action5", uid, gid).Auth()
	t, e := m.Mount(export, auth)
	if e != nil {
		return ErrShare
	}
	defer m.Unmount()
	defer t.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fn(nfsTarget{t, auth})
}
func (t nfsTarget) MkdirAll(dir string, mode os.FileMode) error {
	folder := ""
	for _, part := range strings.Split(dir, "/") {
		folder = path.Join(folder, part)
		if _, _, e := t.Lookup(folder); os.IsNotExist(e) {
			if _, e = t.Mkdir(folder, mode); e != nil {
				return e
			}
		} else if e != nil {
			return e
		}
	}
	return nil
}

type nfsFile struct {
	*nfs.File
	target nfsTarget
	name   string
}

func (f nfsFile) Stat() (os.FileInfo, error) { v, _, e := f.target.Lookup(f.name); return v, e }
func (f nfsFile) Sync() error                { return f.File.Close() } // NFSv3 COMMIT, no file descriptor.
func (t nfsTarget) file(n string) (nfsFile, error) {
	f, e := t.Target.Open(n)
	return nfsFile{f, t, n}, e
}
func (t nfsTarget) Open(n string) (File, error) { return t.file(n) }
func (t nfsTarget) Append(n string, offset int64) (Writer, error) {
	f, e := t.file(n)
	if e != nil {
		return nil, e
	}
	st, e := f.Stat()
	if e != nil || st.Size() != offset {
		return nil, ErrVerify
	}
	_, e = f.Seek(offset, 0)
	return f, e
}
func (t nfsTarget) header(proc uint32) rpc.Header {
	return rpc.Header{Rpcvers: 2, Prog: nfs.Nfs3Prog, Vers: 3, Proc: proc, Cred: t.auth, Verf: rpc.AuthNull}
}
func (t nfsTarget) request(args any) error {
	r, e := t.Call(args)
	if e != nil {
		return e
	}
	status, e := xdr.ReadUint32(r)
	if e != nil {
		return e
	}
	return nfs.NFS3Error(status)
}
func (t nfsTarget) CreateExclusive(n string) (Writer, error) {
	_, dir, e := t.Lookup(path.Dir(n))
	if e != nil {
		return nil, e
	}
	// GUARDED create refuses an existing temporary name.
	args := struct {
		rpc.Header
		Where nfs.Diropargs3
		How   uint32
		Attrs nfs.Sattr3
	}{
		t.header(nfs.NFSProc3Create), nfs.Diropargs3{FH: dir, Filename: path.Base(n)}, 1, nfs.Sattr3{Mode: nfs.SetMode{SetIt: true, Mode: 0600}}}
	if e = t.request(&args); e != nil {
		return nil, e
	}
	return t.file(n)
}
func (t nfsTarget) RenameExclusive(a, b string) error {
	_, src, e := t.Lookup(a)
	if e != nil {
		return e
	}
	_, dir, e := t.Lookup(path.Dir(b))
	if e != nil {
		return e
	}
	// LINK, unlike RENAME, cannot replace the final name.
	args := struct {
		rpc.Header
		File []byte
		Link nfs.Diropargs3
	}{t.header(15), src, nfs.Diropargs3{FH: dir, Filename: path.Base(b)}}
	if e = t.request(&args); e != nil {
		return e
	}
	return t.Remove(a)
}
