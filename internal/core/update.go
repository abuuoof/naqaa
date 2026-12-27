package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Repo is where new versions come from. Releases of any other place are ignored.
const Repo = "abuuoof/naqaa"

const (
	setupName     = "Naqaa-Setup.exe"
	maxSetup      = 200 << 20
	checkEvery    = 6 * time.Hour
	windowGone    = 3 * time.Minute // how long the window must be closed before an update by itself
	updateRetries = 2
)

// updateInfo is what the window shows about new versions.
type updateInfo struct {
	Latest  string    `json:"latest"` // a newer version, or empty
	Ready   bool      `json:"ready"`  // downloaded and verified
	Busy    bool      `json:"busy"`
	Checked time.Time `json:"checked"`
	Error   string    `json:"error"`
}

// updateRecord survives the restart that an update causes.
type updateRecord struct {
	Version string `json:"version"`
	Tries   int    `json:"tries"`
	Window  bool   `json:"window"`  // open the window again afterwards
	Started bool   `json:"started"` // setup closed our window and icon; nobody has brought them back yet
}

type release struct {
	version, url, sum string
	size              int64
}

func parseVersion(s string) (v [3]int, ok bool) {
	p := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(p) != 3 {
		return v, false
	}
	for i, x := range p {
		n, err := strconv.ParseUint(x, 10, 16)
		if err != nil {
			return v, false
		}
		v[i] = int(n)
	}
	return v, true
}

func newer(a, b string) bool {
	x, ok1 := parseVersion(a)
	y, ok2 := parseVersion(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// parseRelease reads GitHub's answer and accepts only a setup file of our own
// repository that comes with a SHA-256 digest.
func parseRelease(b []byte) (release, error) {
	var v struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
			URL    string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return release{}, err
	}
	if _, ok := parseVersion(v.Tag); !ok {
		return release{}, fmt.Errorf("unexpected tag %q", v.Tag)
	}
	for _, s := range v.Assets {
		if s.Name != setupName {
			continue
		}
		sum, ok := strings.CutPrefix(s.Digest, "sha256:")
		raw, err := hex.DecodeString(sum)
		if !ok || err != nil || len(raw) != sha256.Size {
			return release{}, errors.New("the release has no SHA-256 digest")
		}
		if s.URL != "https://github.com/"+Repo+"/releases/download/"+v.Tag+"/"+setupName || s.Size <= 0 || s.Size > maxSetup {
			return release{}, errors.New("unexpected release file")
		}
		return release{strings.TrimPrefix(v.Tag, "v"), s.URL, strings.ToLower(sum), s.Size}, nil
	}
	return release{}, errors.New("the release has no setup file")
}

func (a *App) request(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Naqaa")
	return a.client.Do(req)
}

func (a *App) latestRelease() (release, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := a.request(ctx, "https://api.github.com/repos/"+Repo+"/releases/latest")
	if err != nil {
		return release{}, err
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusNotFound {
		return release{}, nil // nothing published yet
	}
	if r.StatusCode != 200 {
		return release{}, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return release{}, err
	}
	return parseRelease(b)
}

func fileSum(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// download stores the setup file and keeps it only if every byte is as published.
func (a *App) downloadSetup(rel release) error {
	if fileSum(a.opt.Setup) == rel.sum {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	r, err := a.request(ctx, rel.url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", r.StatusCode)
	}
	return saveSetup(a.opt.Setup, r.Body, rel)
}

func saveSetup(path string, from io.Reader, rel release) error {
	os.Remove(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(from, rel.size+1))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && (n != rel.size || hex.EncodeToString(h.Sum(nil)) != rel.sum) {
		err = errors.New("ملف التحديث وصل ناقصًا أو متغيّرًا، وما راح يتركّب")
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// upgrade looks for a new version. It installs it when asked to, or by itself
// when automatic updates are on and the window is closed.
func (a *App) upgrade(asked, install bool) error {
	if !a.upMu.TryLock() {
		if asked {
			return errors.New("التحديث شغّال الآن، انتظر لحظات")
		}
		return nil
	}
	defer a.upMu.Unlock()
	a.mu.Lock()
	u, rel, window := a.update, a.release, time.Since(a.windowSeen) < windowGone
	auto := !a.cfg.ManualUpdate && !a.vpn.Active() // installing would show the real address for a moment
	a.mu.Unlock()
	set := func(f func(*updateInfo)) {
		a.mu.Lock()
		f(&a.update)
		a.mu.Unlock()
	}
	fail := func(err error) error {
		log.Print("update: ", err)
		set(func(u *updateInfo) { u.Error = "تعذّر التحديث: " + shorten(err) })
		return err
	}
	if !asked && !auto {
		return nil
	}
	set(func(u *updateInfo) { u.Busy = true })
	defer set(func(u *updateInfo) { u.Busy = false })

	if asked && !install || time.Since(u.Checked) > checkEvery {
		found, err := a.latestRelease()
		set(func(u *updateInfo) { u.Checked, u.Error = time.Now(), "" })
		if err != nil {
			return fail(err)
		}
		if !newer(found.version, a.opt.Version) {
			found = release{}
		}
		rel = found
		a.mu.Lock()
		a.release, a.update.Latest, a.update.Ready = rel, rel.version, false
		a.mu.Unlock()
		if rel.version == "" && a.opt.Setup != "" {
			os.Remove(a.opt.Setup)
		}
	}
	if rel.version == "" || a.opt.Install == nil || asked && !install {
		return nil
	}
	var rec updateRecord
	readJSON(a.path("update.json"), &rec)
	if rec.Version != rel.version {
		rec = updateRecord{Version: rel.version}
	}
	if !asked && rec.Tries >= updateRetries {
		return nil // it did not work here; the person can still press the button
	}
	if !a.isReady() {
		if err := a.downloadSetup(rel); err != nil {
			// Ask again later instead of every minute.
			a.mu.Lock()
			a.release = release{}
			a.mu.Unlock()
			return fail(err)
		}
		set(func(u *updateInfo) { u.Ready = true })
	}
	if !install && window {
		return nil
	}
	if fileSum(a.opt.Setup) != rel.sum { // nobody may swap it in between
		set(func(u *updateInfo) { u.Ready = false })
		return fail(errors.New("ملف التحديث تغيّر، وراح يتنزّل من جديد"))
	}
	rec.Tries++
	rec.Window, rec.Started = install, true
	if err := writeJSON(a.path("update.json"), rec); err != nil {
		return fail(err)
	}
	log.Printf("installing %s", rel.version)
	if err := a.opt.Install(a.opt.Setup); err != nil {
		return fail(err)
	}
	return nil
}

func (a *App) isReady() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.update.Ready
}

// Updated reports whether this is the first start after an update, successful
// or not, and whether the window was open before it. Setup closes the window
// and the tray icon either way, so the caller brings them back.
func (a *App) Updated() (restarted, window bool) {
	var rec updateRecord
	if readJSON(a.path("update.json"), &rec) != nil {
		return false, false
	}
	if !newer(rec.Version, a.opt.Version) {
		os.Remove(a.path("update.json"))
		if rec.Version != a.opt.Version {
			return false, false
		}
		log.Printf("updated to %s", a.opt.Version)
		return true, rec.Window
	}
	if !rec.Started {
		return false, false
	}
	log.Printf("the update to %s did not finish", rec.Version)
	a.mu.Lock()
	a.update.Error = "ما كمل التحديث إلى " + rec.Version + "، ورجعت نسختك السابقة. جرّب مرة ثانية"
	a.mu.Unlock()
	window, rec.Window, rec.Started = rec.Window, false, false // the number of tries stays
	if err := writeJSON(a.path("update.json"), rec); err != nil {
		log.Print("update: ", err)
	}
	return true, window
}
