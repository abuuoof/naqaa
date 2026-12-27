// Command wgserver is a WireGuard server for the tests. It answers every ping,
// whatever the address, with its own TTL. So a ping that is answered at all
// went through the tunnel, and the TTL tells through which server.
//
//	wgserver <folder for the .conf file> <name> <port> <ttl>
package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
)

type echo struct {
	out    chan []byte
	events chan tun.Event
	ttl    byte
}

func (*echo) File() *os.File             { return nil }
func (*echo) MTU() (int, error)          { return 1420, nil }
func (*echo) Name() (string, error)      { return "echo", nil }
func (e *echo) Events() <-chan tun.Event { return e.events }
func (e *echo) Close() error             { close(e.out); close(e.events); return nil }
func (*echo) BatchSize() int             { return 1 }
func (e *echo) Read(b [][]byte, n []int, at int) (int, error) {
	p, ok := <-e.out
	if !ok {
		return 0, os.ErrClosed
	}
	n[0] = copy(b[0][at:], p)
	return 1, nil
}

func (e *echo) Write(b [][]byte, at int) (int, error) {
	for _, x := range b {
		if p := answer(append([]byte(nil), x[at:]...), e.ttl); p != nil {
			select {
			case e.out <- p:
			default:
			}
		}
	}
	return len(b), nil
}

func sum(b []byte, s uint32) uint16 {
	for ; len(b) > 1; b = b[2:] {
		s += uint32(binary.BigEndian.Uint16(b))
	}
	if len(b) == 1 {
		s += uint32(b[0]) << 8
	}
	for s > 0xffff {
		s = s>>16 + s&0xffff
	}
	return ^uint16(s)
}

func swap(a, b []byte) {
	for i := range a {
		a[i], b[i] = b[i], a[i]
	}
}

func answer(p []byte, ttl byte) []byte {
	switch {
	case len(p) >= 28 && p[0] == 0x45 && p[9] == 1 && p[20] == 8: // IPv4 echo
		swap(p[12:16], p[16:20])
		p[8], p[10], p[11] = ttl, 0, 0
		binary.BigEndian.PutUint16(p[10:], sum(p[:20], 0))
		c := p[20:]
		c[0], c[2], c[3] = 0, 0, 0
		binary.BigEndian.PutUint16(c[2:], sum(c, 0))
		return p
	case len(p) >= 48 && p[0]>>4 == 6 && p[6] == 58 && p[40] == 128: // IPv6 echo
		swap(p[8:24], p[24:40])
		p[7] = ttl
		c := p[40:]
		c[0], c[2], c[3] = 129, 0, 0
		s := uint32(^sum(p[8:40], uint32(len(c))+58))
		binary.BigEndian.PutUint16(c[2:], sum(c, s))
		return p
	}
	return nil
}

func key() *ecdh.PrivateKey {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	return k
}

func main() {
	folder, name, port := os.Args[1], os.Args[2], os.Args[3]
	var ttl byte
	fmt.Sscan(os.Args[4], &ttl)
	server, client := key(), key()
	// Not NewDefaultBind: on Windows its socket stops receiving for good once a
	// client's port closes ("connection reset"), which happens whenever Naqaa
	// switches off or crashes. Go's own sockets ignore that.
	d := device.NewDevice(&echo{make(chan []byte, 64), make(chan tun.Event, 1), ttl}, conn.NewStdNetBind(), device.NewLogger(device.LogLevelVerbose, name+": "))
	err := d.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%s\npublic_key=%s\nallowed_ip=0.0.0.0/0\nallowed_ip=::/0\n",
		hex.EncodeToString(server.Bytes()), port, hex.EncodeToString(client.PublicKey().Bytes())))
	if err == nil {
		err = d.Up()
	}
	if err != nil {
		log.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString
	conf := fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = 10.2.0.2/32\nDNS = 10.2.0.1\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0\nEndpoint = 127.0.0.1:%s\n",
		b64(client.Bytes()), b64(server.PublicKey().Bytes()), port)
	if err := os.WriteFile(filepath.Join(folder, name+".conf"), []byte(conf), 0o600); err != nil {
		log.Fatal(err)
	}
	fmt.Println("ready")
	<-d.Wait()
}
