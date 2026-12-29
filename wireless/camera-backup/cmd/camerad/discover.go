package main

import (
	"context"
	"golang.org/x/net/dns/dnsmessage"
	"net"
	"sort"
	"strings"
	"time"
)

// Only listen for advertised SMB services. No address sweep or automatic login.
func discover(ctx context.Context) (diagnostic, error) {
	ip := privateIP()
	if ip == nil {
		return diagnostic{}, errNetwork
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	if err != nil {
		return diagnostic{}, err
	}
	defer c.Close()
	q := dnsmessage.Message{Header: dnsmessage.Header{ID: 204}, Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName("_smb._tcp.local."), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}}}
	data, err := q.Pack()
	if err != nil {
		return diagnostic{}, err
	}
	c.SetDeadline(time.Now().Add(2500 * time.Millisecond))
	if _, err = c.WriteToUDP(data, &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}); err != nil {
		return diagnostic{}, err
	}
	d := diagnostic{Message: "discover"}
	seen := map[string]bool{}
	var buf [9000]byte
	for ctx.Err() == nil && len(seen) < 64 {
		n, src, e := c.ReadFromUDP(buf[:])
		if e != nil {
			if netErr, ok := e.(net.Error); ok && netErr.Timeout() {
				break
			}
			return d, e
		}
		var m dnsmessage.Message
		if !src.IP.IsPrivate() || src.Port != 5353 || m.Unpack(buf[:n]) != nil || !m.Response {
			continue
		}
		for _, rr := range m.Answers {
			if rr.Header.Type == dnsmessage.TypePTR && rr.Header.TTL > 0 && strings.EqualFold(rr.Header.Name.String(), "_smb._tcp.local.") && !seen[src.IP.String()] {
				seen[src.IP.String()] = true
				d.Names = append(d.Names, src.IP.String())
			}
		}
	}
	sort.Strings(d.Names)
	return d, ctx.Err()
}
