package filter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func engine(t *testing.T, text string, user map[string]bool) *Engine {
	t.Helper()
	l, err := Parse("t", strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return Build([]*List{l}, user)
}

func TestSyntax(t *testing.T) {
	e := engine(t, "[Adblock Plus]\r\n! note\r\n||ads.com^\r\n@@||good.ads.com^|\n0.0.0.0 host.net www.host.net # x\nplain.org\n*.wild.io\n||px*.tail.ru^\n||rotator.\n-attr.sdk.com^\n.infox.sg^\n||old.com\n||mod.com^$dnstype=A\n/regex/\n", nil)
	for host, want := range map[string]bool{
		"ads.com": true, "a.b.ads.com": true, "ADS.com.": true, "notads.com": false,
		"good.ads.com": false, "x.good.ads.com": false,
		"host.net": true, "www.host.net": true, "x.host.net": false,
		"plain.org": true, "sub.plain.org": false, "a.wild.io": true,
		"px12.tail.ru": true, "a.px1.tail.ru": true, "xpx1.tail.ru": false, "px1.tail.ru.com": false,
		"rotator.foo.com": true, "a.rotator.foo.com": true, "myrotator.foo.com": false,
		"x-attr.sdk.com": true, "sdk.com": false, "a.infox.sg": true, "infox.sg": false,
		"old.com": true, "mod.com": false, "com": false,
	} {
		if got := e.Check(host).Blocked; got != want {
			t.Errorf("%s: blocked=%v want %v", host, got, want)
		}
	}
}

func TestUserRulesWin(t *testing.T) {
	e := engine(t, "||ads.com^\n@@||ok.com^\n", map[string]bool{"ads.com": false, "bad.ads.com": true, "ok.com": true})
	for host, want := range map[string]bool{"ads.com": false, "x.ads.com": false, "bad.ads.com": true, "ok.com": true} {
		if got := e.Check(host); got.Blocked != want || got.Source != "user" {
			t.Errorf("%s: %+v want blocked=%v", host, got, want)
		}
	}
}

// TestRealLists guards against a list change that breaks everyday sites.
func TestRealLists(t *testing.T) {
	files, _ := filepath.Glob("../../assets/lists/*.gz")
	if len(files) == 0 {
		t.Skip("lists not fetched")
	}
	var lists []*List
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		l, err := ParseGzip(filepath.Base(f), fh)
		fh.Close()
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d rules, %d skipped", l.ID, l.Rules, l.Skipped)
		lists = append(lists, l)
	}
	e := Build(lists, nil)
	for _, h := range []string{"doubleclick.net", "securepubads.g.doubleclick.net", "pagead2.googlesyndication.com", "google-analytics.com", "adservice.google.com", "static.criteo.net", "trc.taboola.com", "ib.adnxs.com", "propellerads.com", "vortex.data.microsoft.com"} {
		if !e.Check(h).Blocked {
			t.Errorf("not blocked: %s", h)
		}
	}
	for _, h := range []string{"google.com", "www.youtube.com", "i.ytimg.com", "rr3---sn-hgn7yn7l.googlevideo.com", "web.whatsapp.com", "www.instagram.com", "x.com", "github.com", "login.live.com", "www.netflix.com", "store.steampowered.com", "www.noon.com", "www.amazon.ae", "tamm.abudhabi", "www.emiratesnbd.com", "smartpass.uaepass.ae", "www.stcpay.com.sa", "absher.sa", "wikipedia.org", "windowsupdate.com", "www.epicgames.com", "discord.com", "speed.cloudflare.com"} {
		if v := e.Check(h); v.Blocked {
			t.Errorf("wrongly blocked: %s by %s %s", h, v.Source, v.Rule)
		}
	}
}

func BenchmarkCheck(b *testing.B) {
	l, _ := Parse("t", strings.NewReader("||ads.com^\n"))
	e := Build([]*List{l}, nil)
	for i := 0; i < b.N; i++ {
		e.Check("a.b.c.example.com")
	}
}
