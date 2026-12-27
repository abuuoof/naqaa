package vpn

import (
	"context"
	"encoding/base64"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var k = base64.StdEncoding.EncodeToString(make([]byte, 32))

func file(endpoint string) string {
	return "[Interface]\r\n# Key for test\r\nPrivateKey = " + k + "\r\nAddress = 10.2.0.2/32\r\nDNS = 10.2.0.1\r\nPostUp = calc.exe\r\n\r\n[Peer]\r\nPublicKey = " + k + "\r\nAllowedIPs = 0.0.0.0/0, ::/0\r\nEndpoint = " + endpoint + "\r\n"
}

func TestParse(t *testing.T) {
	s, err := Parse("a", file("192.0.2.1:51820"))
	if err != nil || s.Endpoint != "192.0.2.1:51820" || s.Addresses[0].String() != "10.2.0.2/32" || s.DNS[0].String() != "10.2.0.1" {
		t.Fatal(s, err)
	}
	good := file("192.0.2.1:51820")
	for what, bad := range map[string]string{
		"empty": "", "html": "<html>", "no key": strings.Replace(good, "PrivateKey", "Nothing", 1),
		"short key": strings.Replace(good, k, "AAAA", 1), "port": file("192.0.2.1:0"), "no port": file("192.0.2.1"),
		"split": strings.Replace(good, "0.0.0.0/0, ::/0", "10.0.0.0/8", 1), "two peers": good + "[Peer]\nPublicKey = " + k + "\n",
		"address": strings.Replace(good, "10.2.0.2/32", "home", 1),
	} {
		if _, err := Parse("a", bad); err == nil {
			t.Error("accepted: ", what)
		}
	}
}

type fake struct {
	mu     sync.Mutex
	dead   map[string]bool
	now    string
	heard  time.Time
	routed bool
	open   bool
	used   []string
}

func (f *fake) Use(_ Server, to netip.AddrPort) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now, f.heard = to.Addr().String(), time.Time{}
	f.used = append(f.used, f.now)
	if !f.dead[f.now] {
		f.heard = time.Now()
	}
	return nil
}
func (f *fake) Heard() (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heard, nil
}
func (f *fake) Route([]netip.Addr) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.heard.IsZero() {
		return errors.New("routed to a dead server")
	}
	f.routed = true
	return nil
}
func (f *fake) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routed, f.open = false, false
	return nil
}
func (f *fake) kill(ip string, dead bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dead[ip] = dead
	if dead && f.now == ip {
		f.heard = time.Now().Add(-time.Hour)
	}
}
func (f *fake) state() (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now, f.routed
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 400 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("never happened: ", what)
}

func TestVPN(t *testing.T) {
	a, s, g, l := answer, stale, again, look
	answer, stale, again, look = 60*time.Millisecond, time.Minute, 20*time.Millisecond, 5*time.Millisecond
	defer func() { answer, stale, again, look = a, s, g, l }()
	f := &fake{dead: map[string]bool{}}
	opt := Options{File: filepath.Join(t.TempDir(), "vpn.dat"), Changed: func() {}, DNS: func() []netip.Addr { return nil }}
	open := func() (link, error) { f.mu.Lock(); f.open = true; f.mu.Unlock(); return f, nil }
	find := func(context.Context) (string, string) { ip, _ := f.state(); return ip, "NL" }
	v := newVPN(opt, open, find)
	if v.Switch(true) == nil {
		t.Error("on without a server")
	}
	for _, n := range []string{"1", "2", "3"} {
		if err := v.Add("s"+n+".conf", file("192.0.2."+n+":51820")); err != nil {
			t.Fatal(err)
		}
	}
	ready := func(server string) func() bool {
		return func() bool {
			s := v.Snapshot()
			return s.Phase == "ready" && s.Server == server && s.IP == "192.0.2."+server[1:] && s.Closed
		}
	}

	f.kill("192.0.2.1", true)
	if err := v.Switch(true); err != nil {
		t.Fatal(err)
	}
	until(t, "skips a dead server", ready("s2"))
	v.Next()
	until(t, "changes when asked", ready("s3"))
	v.set(func(s *State) { s.Until = time.Now().UnixMilli() })
	until(t, "changes by the clock, past the dead one", ready("s2"))
	f.kill("192.0.2.2", true)
	until(t, "leaves a silent server", ready("s3"))
	f.kill("192.0.2.3", true)
	until(t, "all are dead", func() bool { return v.Snapshot().Phase == "error" })
	if _, routed := f.state(); !routed || !v.Active() {
		t.Error("the computer went out with its own address")
	}
	f.kill("192.0.2.1", false)
	until(t, "comes back", ready("s1"))

	if err := v.SetMinutes(7); err == nil {
		t.Error("7 minutes")
	}
	v.SetMinutes(5)
	if d := time.Until(time.UnixMilli(v.Snapshot().Until)); d < 4*time.Minute || d > 5*time.Minute {
		t.Error("next change in ", d)
	}

	v.Close()
	if _, routed := f.state(); routed || f.open {
		t.Error("still there after closing")
	}
	w := newVPN(opt, open, find)
	if s := w.Snapshot(); !s.On || s.Minutes != 5 || len(s.Servers) != 3 {
		t.Errorf("not remembered: %+v", s)
	}
	w.Resume()
	until(t, "connects after a restart", func() bool { return w.Snapshot().Phase == "ready" })
	for _, n := range []string{"s1", "s2", "s3"} {
		w.Remove(n)
	}
	if s := w.Snapshot(); s.On || s.Phase != "off" || w.Active() {
		t.Errorf("%+v", s)
	}
	os.WriteFile(opt.File, []byte("broken"), 0o600)
	if s := newVPN(opt, open, find).Snapshot(); s.On || s.Minutes != 10 {
		t.Errorf("broken file: %+v", s)
	}
}
