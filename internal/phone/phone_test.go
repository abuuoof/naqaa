package phone

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	"tailscale.com/ipn"
	"tailscale.com/ipn/store/mem"
	"tailscale.com/net/netns"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
)

var everything = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}

// exit answers every connection with its own name, the network and the address.
func exit(name string, n *atomic.Int32) Dial {
	return func(_ context.Context, network, addr string) (net.Conn, error) {
		n.Add(1)
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			r := bufio.NewReader(b)
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				fmt.Fprintf(b, "%s %s %s %s", name, network, addr, line)
			}
		}()
		return a, nil
	}
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("never happened: " + what)
}

type world struct {
	link          *Link
	phone         *tsnet.Server
	direct, tor   atomic.Int32
	dir, control  string
	offline       atomic.Bool
	blockedByRule atomic.Value
}

func (w *world) options() Options {
	hidden := exit("hidden", &w.tor)
	return Options{Dir: w.dir, Name: "naqaa", control: w.control,
		Blocked: func(h string) bool { return h == w.blockedByRule.Load() },
		Direct:  exit("direct", &w.direct),
		Hidden: func(ctx context.Context, n, a string) (net.Conn, error) {
			if w.offline.Load() {
				return nil, errors.New("offline")
			}
			return hidden(ctx, n, a)
		}}
}

// setup links a phone to Naqaa on a private copy of Tailscale's servers.
func setup(t *testing.T) *world {
	netns.SetEnabled(false)
	t.Cleanup(func() { netns.SetEnabled(true) })
	control := &testcontrol.Server{DERPMap: integration.RunDERPAndSTUN(t, func(string, ...any) {}, "127.0.0.1"),
		DNSConfig: &tailcfg.DNSConfig{Proxied: true}, MagicDNSDomain: "tail-scale.ts.net", Logf: func(string, ...any) {}}
	control.HTTPTestServer = httptest.NewUnstartedServer(control)
	control.HTTPTestServer.Start()
	t.Cleanup(control.HTTPTestServer.Close)

	w := &world{dir: t.TempDir(), control: control.HTTPTestServer.URL}
	w.blockedByRule.Store("ads.test")
	l, err := Start(w.options())
	if err != nil {
		t.Fatal(err)
	}
	w.link = l
	t.Cleanup(func() { w.link.Close() })

	w.phone = &tsnet.Server{Dir: t.TempDir(), ControlURL: w.control, Hostname: "my-iphone", Store: new(mem.Store), Ephemeral: true, Logf: func(string, ...any) {}}
	t.Cleanup(func() { w.phone.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if _, err := w.phone.Up(ctx); err != nil {
		t.Fatal(err)
	}
	wait(t, "Naqaa waits for the owner's approval", func() bool { return l.State().Phase == "approve" })
	st, err := l.lc.StatusWithoutPeers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	control.SetSubnetRoutes(st.Self.PublicKey, everything)
	wait(t, "ready", func() bool { return l.State().Phase == "ready" })

	lc, err := w.phone.LocalClient()
	if err != nil {
		t.Fatal(err)
	}
	wait(t, "the phone may use Naqaa as its exit", func() bool {
		s, err := lc.Status(ctx)
		if err != nil {
			return false
		}
		for _, p := range s.Peer {
			if p.ID == st.Self.ID && p.ExitNodeOption {
				return true
			}
		}
		return false
	})
	if _, err := lc.EditPrefs(ctx, &ipn.MaskedPrefs{Prefs: ipn.Prefs{ExitNodeID: st.Self.ID}, ExitNodeIDSet: true}); err != nil {
		t.Fatal(err)
	}
	wait(t, "the phone in the list", func() bool { return len(l.State().Phones) == 1 })
	return w
}

func (w *world) id() string { return w.link.State().Phones[0].ID }

// ask sends one line from the phone and returns the answer.
func (w *world) ask(network, addr string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := w.phone.Dial(ctx, network, addr)
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(c, "hi\n"); err != nil {
		return "", err
	}
	return bufio.NewReader(c).ReadString('\n')
}

func reply(host, ip string) []byte {
	m := new(dns.Msg)
	m.SetQuestion(host+".", dns.TypeA)
	m.Response = true
	rr, _ := dns.NewRR(host + ". 60 IN A " + ip)
	m.Answer = append(m.Answer, rr)
	b, _ := m.Pack()
	return b
}

func TestPhone(t *testing.T) {
	w := setup(t)
	l := w.link
	last := func() Event {
		all := l.Events(w.id(), 0)
		if len(all) == 0 {
			return Event{}
		}
		return all[len(all)-1]
	}

	if s := l.State(); s.Phones[0].Name != "my-iphone" {
		t.Errorf("phone = %+v", s.Phones[0])
	}

	// Ordinary traffic leaves from this computer, named after what the phone asked for.
	l.answered(w.id(), reply("news.test", "8.8.4.4"))
	var got string
	wait(t, "a first connection", func() bool { got, _ = w.ask("tcp", "8.8.4.4:443"); return got != "" })
	if got != "direct tcp 8.8.4.4:443 hi\n" {
		t.Errorf("tcp answer %q", got)
	}
	if e := last(); e.Host != "news.test" || e.Status != "ok" || e.Hidden {
		t.Errorf("log: %+v", e)
	}
	if got, err := w.ask("udp", "8.8.4.4:3478"); got != "direct udp 8.8.4.4:3478 hi\n" {
		t.Errorf("udp answer %q %v", got, err)
	}

	// Blocked names are counted for this phone, and refused again at the connection.
	l.answered(w.id(), reply("cname.test", "0.0.0.0"))
	if e := last(); e.Host != "cname.test" || e.Status != "blocked" {
		t.Errorf("log: %+v", e)
	}
	l.answered(w.id(), reply("ads.test", "9.9.9.9"))
	before := w.direct.Load()
	if got, err := w.ask("tcp", "9.9.9.9:443"); err == nil {
		t.Errorf("an ad came through: %q", got)
	}
	if p := l.State().Phones[0]; p.Blocked < 3 || p.Asked != 3 {
		t.Errorf("counts: %+v", p)
	}

	// The phone cannot reach this computer or the home network.
	for _, a := range []string{"192.168.1.1:80", "10.0.0.1:80", "169.254.169.254:80"} {
		if got, err := w.ask("tcp", a); err == nil {
			t.Errorf("%s answered %q", a, got)
		}
	}
	if n := w.direct.Load(); n != before {
		t.Errorf("%d connections were made for refused addresses", n-before)
	}

	// Hidden: only through the private connection, and never openly.
	if err := l.SetHidden(true); err != nil {
		t.Fatal(err)
	}
	before = w.direct.Load()
	if got, err := w.ask("tcp", "8.8.4.4:443"); got != "hidden tcp 8.8.4.4:443 hi\n" {
		t.Errorf("hidden answer %q %v", got, err)
	}
	if !last().Hidden {
		t.Errorf("log: %+v", last())
	}
	if got, err := w.ask("udp", "8.8.4.4:3478"); err == nil {
		t.Errorf("udp left while hidden: %q", got)
	}
	if got, err := w.ask("tcp", "[2001:4860:4860::8888]:443"); err == nil {
		t.Errorf("IPv6 left while hidden: %q", got)
	}
	w.offline.Store(true)
	if got, err := w.ask("tcp", "8.8.4.4:443"); err == nil {
		t.Errorf("answered without a private connection: %q", got)
	}
	w.offline.Store(false)
	if n := w.direct.Load(); n != before {
		t.Errorf("%d connections left openly while hidden", n-before)
	}

	// The choice and the identity survive a restart.
	l.Close()
	again, err := Start(w.options())
	if err != nil {
		t.Fatal(err)
	}
	w.link = again
	wait(t, "ready after a restart", func() bool { s := again.State(); return s.Phase == "ready" && len(s.Phones) == 1 })
	if !again.State().Hidden {
		t.Error("the phones became visible after a restart")
	}
}

// A phone's question travels through Tailscale to the hook that logs it.
func TestQuestion(t *testing.T) {
	w := setup(t)
	lc, _ := w.phone.LocalClient()
	wait(t, "a logged question", func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		lc.QueryDNS(ctx, "question.invalid.", "A")
		return slices.ContainsFunc(w.link.Events(w.id(), 0), func(e Event) bool { return strings.HasPrefix(e.Host, "question.invalid") })
	})
}

func TestOutside(t *testing.T) {
	for ip, want := range map[string]bool{"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.1.2.3": false,
		"192.168.0.1": false, "100.100.100.100": false, "::1": false, "fd7a:115c:a1e0::1": false, "::ffff:192.168.0.1": false,
		"0.0.0.0": false, "169.254.1.1": false, "224.0.0.1": false, "255.255.255.255": false} {
		if got := outside(netip.MustParseAddr(ip)); got != want {
			t.Errorf("outside(%s) = %t", ip, got)
		}
	}
}
