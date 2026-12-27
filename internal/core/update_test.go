package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.1.0", "1.0.3", true}, {"v1.10.0", "1.9.9", true}, {"1.0.3", "1.0.3", false}, {"1.0.2", "1.0.3", false},
		{"2.0", "1.0.0", false}, {"1.0.0-beta", "0.0.1", false}, {"", "1.0.0", false}, {"1.0.0", "dev", false},
	} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, !c.want)
		}
	}
}

func answer(tag, url, digest string, size int) string {
	return fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":"other.zip"},{"name":"Naqaa-Setup.exe","size":%d,"digest":%q,"browser_download_url":%q}]}`, tag, size, digest, url)
}

func TestParseRelease(t *testing.T) {
	sum := "sha256:" + strings.Repeat("ab", 32)
	good := "https://github.com/" + Repo + "/releases/download/v1.2.3/Naqaa-Setup.exe"
	if r, err := parseRelease([]byte(answer("v1.2.3", good, sum, 5))); err != nil || r.version != "1.2.3" || r.url != good {
		t.Fatal(r, err)
	}
	for name, s := range map[string]string{
		"other repository": answer("v1.2.3", "https://github.com/evil/naqaa/releases/download/v1.2.3/Naqaa-Setup.exe", sum, 5),
		"other host":       answer("v1.2.3", "https://github.com.evil.test/x", sum, 5),
		"no digest":        answer("v1.2.3", good, "", 5),
		"short digest":     answer("v1.2.3", good, "sha256:abcd", 5),
		"odd tag":          answer("nightly", good, sum, 5),
		"huge":             answer("v1.2.3", good, sum, maxSetup+1),
		"no file":          `{"tag_name":"v1.2.3","assets":[]}`,
	} {
		if _, err := parseRelease([]byte(s)); err == nil {
			t.Error("accepted: ", name)
		}
	}
}

// github answers like GitHub does, without a network.
type github struct {
	tag, body, digest string
	calls             int
}

func (g *github) RoundTrip(r *http.Request) (*http.Response, error) {
	g.calls++
	url := "https://github.com/" + Repo + "/releases/download/" + g.tag + "/Naqaa-Setup.exe"
	res := func(code int, s string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(s)), Header: http.Header{}, Request: r}, nil
	}
	switch r.URL.String() {
	case "https://api.github.com/repos/" + Repo + "/releases/latest":
		return res(200, answer(g.tag, url, g.digest, 9))
	case url:
		return res(200, g.body)
	}
	return res(404, "")
}

func updater(t *testing.T, g *github) (*App, *int) {
	a := start(t, t.TempDir())
	t.Cleanup(a.Stop)
	n := new(int)
	a.opt.Version = "1.0.0"
	a.opt.Setup = filepath.Join(t.TempDir(), "up.exe")
	a.opt.Install = func(p string) error {
		if b, _ := os.ReadFile(p); string(b) != "the setup" {
			t.Errorf("installed %q", b)
		}
		*n++
		return nil
	}
	a.client = &http.Client{Transport: g}
	return a, n
}

func sumOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(h[:])
}

func TestUpgrade(t *testing.T) {
	g := &github{tag: "v1.1.0", body: "the setup", digest: sumOf("the setup")}
	a, n := updater(t, g)

	a.windowSeen = time.Now()
	a.upgrade(false, false)
	if *n != 0 || !a.isReady() {
		t.Fatal("an open window must not be closed", *n, a.update)
	}
	a.windowSeen = time.Now().Add(-time.Hour)
	for range 5 { // the setup runs but the version stays the same
		a.upgrade(false, false)
	}
	if *n != updateRetries {
		t.Errorf("%d automatic attempts", *n)
	}
	if g.calls != 2 {
		t.Errorf("%d requests, want one check and one download", g.calls)
	}
	if err := a.upgrade(true, true); err != nil || *n != updateRetries+1 {
		t.Error("the button must still work", err, *n)
	}
	a.opt.Version = "1.1.0"
	if up, window := a.Updated(); !up || !window {
		t.Error("update not noticed", up, window)
	}
	if up, _ := a.Updated(); up {
		t.Error("noticed twice")
	}
}

func TestUpgradeRefusals(t *testing.T) {
	t.Run("changed file", func(t *testing.T) {
		a, n := updater(t, &github{tag: "v1.1.0", body: "a virus!!", digest: sumOf("the setup")})
		a.upgrade(false, false)
		if _, err := os.Stat(a.opt.Setup); *n != 0 || err == nil || a.update.Error == "" {
			t.Error("a changed file was kept or run", *n, err)
		}
	})
	t.Run("swapped on disk", func(t *testing.T) {
		a, n := updater(t, &github{tag: "v1.1.0", body: "the setup", digest: sumOf("the setup")})
		a.windowSeen = time.Now()
		a.upgrade(false, false)
		os.WriteFile(a.opt.Setup, []byte("a virus!!"), 0o600)
		if a.upgrade(true, true) == nil || *n != 0 {
			t.Error("ran a swapped file")
		}
	})
	t.Run("older release", func(t *testing.T) {
		a, n := updater(t, &github{tag: "v0.9.0", body: "the setup", digest: sumOf("the setup")})
		a.upgrade(false, false)
		if *n != 0 || a.update.Latest != "" {
			t.Error("went back to an older version")
		}
	})
	t.Run("switched off", func(t *testing.T) {
		g := &github{tag: "v1.1.0", body: "the setup", digest: sumOf("the setup")}
		a, n := updater(t, g)
		a.cfg.ManualUpdate = true
		a.upgrade(false, false)
		if g.calls != 0 || *n != 0 {
			t.Error("asked GitHub although it is off")
		}
		if err := a.upgrade(true, false); err != nil || a.update.Latest != "1.1.0" || *n != 0 {
			t.Error("looking must only look", err, a.update, *n)
		}
	})
}

func TestUpdatedAfterFailure(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir(), Version: "1.0.0"}}
	if err := writeJSON(a.path("update.json"), updateRecord{Version: "1.1.0", Tries: 1, Window: true, Started: true}); err != nil {
		t.Fatal(err)
	}
	if back, window := a.Updated(); !back || !window || a.update.Error == "" {
		t.Error("the window must come back and say that the update failed")
	}
	if back, _ := a.Updated(); back {
		t.Error("only the first start brings the window back")
	}
	var rec updateRecord
	if readJSON(a.path("update.json"), &rec) != nil || rec.Tries != 1 {
		t.Error("the number of tries is lost:", rec)
	}
}
