package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"naqaa/internal/private"
)

// session is what a second start needs to open another window of the same
// private browser.
type session struct {
	Browser string `json:"browser"`
	Proxy   string `json:"proxy"`
	Profile string `json:"profile"`
}

func privateDir() string  { return filepath.Join(userDir(), "private") }
func sessionFile() string { return filepath.Join(privateDir(), "session.json") }

type privateRule struct {
	On      bool
	Blocked bool
	Instead string
}

// askPrivate asks the service on behalf of "browser" or "hide".
func askPrivate(host, who string) (v privateRule, ok bool) {
	rt, ok := connect(0)
	if !ok {
		return v, false
	}
	r, err := call(rt, "GET", "private?for="+who+"&host="+url.QueryEscape(host), nil)
	if err != nil {
		return v, false
	}
	defer r.Body.Close()
	return v, json.NewDecoder(r.Body).Decode(&v) == nil
}

// rules remembers the answers of the service for a moment: a page asks for the
// same few hosts again and again.
type rules struct {
	who  string
	mu   sync.Mutex
	seen map[string]privateRule
	born time.Time
}

func (c *rules) check(host string) private.Verdict {
	c.mu.Lock()
	if time.Since(c.born) > 20*time.Second {
		c.seen, c.born = map[string]privateRule{}, time.Now()
	}
	v, ok := c.seen[host]
	c.mu.Unlock()
	if !ok {
		if v, ok = askPrivate(host, c.who); ok {
			c.mu.Lock()
			c.seen[host] = v
			c.mu.Unlock()
		}
	}
	return private.Verdict{Blocked: v.Blocked, Instead: v.Instead}
}

// runPrivate opens the private browser and stays until its last window closes.
func runPrivate() error {
	if v, ok := askPrivate("", "browser"); ok && !v.On {
		return errors.New("المتصفح الخاص مطفأ. شغّله من صفحة «الخصوصية» في نقاء.")
	}
	if !single("NaqaaPrivate") {
		return anotherWindow()
	}
	browser := ""
	for _, b := range []string{"chrome.exe", "msedge.exe", "brave.exe"} {
		if browser = browserPath(b); browser != "" {
			break
		}
	}
	if browser == "" {
		return errors.New("المتصفح الخاص يحتاج كروم أو إيدج أو بريف على جهازك.")
	}
	job, err := newJob()
	if err != nil {
		return err
	}
	// Leftovers of a session that was cut short.
	old, _ := filepath.Glob(filepath.Join(privateDir(), "profile-*"))
	for _, d := range old {
		os.RemoveAll(d)
	}
	os.Remove(sessionFile())
	if err := os.MkdirAll(privateDir(), 0o700); err != nil {
		return err
	}
	profile, err := os.MkdirTemp(privateDir(), "profile-")
	if err != nil {
		return err
	}
	defer clean(profile)

	logTo(appLog())
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	p, tor, err := newPrivate(ctx, privateDir(), "browser", job)
	if err != nil {
		return err
	}
	defer p.Close()
	go tor()

	s := session{browser, p.Addr(), profile}
	if err := prepareProfile(profile); err != nil {
		return err
	}
	b := s.command()
	if err := b.Start(); err != nil {
		return errors.New("ما قدرنا نفتح المتصفح: " + err.Error())
	}
	job.add(b.Process.Pid) // it must never outlive the proxy
	if j, err := json.Marshal(s); err == nil {
		os.WriteFile(sessionFile(), j, 0o600)
	}
	defer os.Remove(sessionFile())

	done := make(chan struct{})
	go func() { b.Wait(); close(done) }()
	for t := time.NewTicker(30 * time.Second); ; {
		select {
		case <-done:
			return nil
		case <-t.C:
			// Also keeps an update from closing the browser.
			if v, ok := askPrivate("", "browser"); ok && !v.On {
				b.Process.Kill()
			}
		}
	}
}

// newPrivate prepares a private connection. The returned function runs Tor for
// it, until Tor or ctx ends.
func newPrivate(ctx context.Context, data, who string, job job) (*private.Proxy, func(), error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	tor := filepath.Join(filepath.Dir(exe), "tor")
	if _, err := os.Stat(filepath.Join(tor, "tor.exe")); err != nil {
		return nil, nil, errors.New("محرك Tor ناقص. أعد تثبيت نقاء، وإذا رجعت المشكلة شوف برنامج الحماية في جهازك.")
	}
	var p *private.Proxy
	run := func() {
		p.RunTor(ctx, filepath.Join(tor, "tor.exe"), func(c *exec.Cmd) {
			c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, HideWindow: true}
		}, func(t *os.Process) { job.add(t.Pid) })
	}
	c := &rules{who: who}
	// The button on the start page starts Tor again.
	p, err = private.Start(private.Options{Data: data, GeoIP: tor, Page: uiFS(), Check: c.check, Retry: run})
	return p, run, err
}

// anotherWindow opens one more window of the running private browser.
func anotherWindow() error {
	for range 40 { // it may be just starting
		var s session
		if b, err := os.ReadFile(sessionFile()); err == nil && json.Unmarshal(b, &s) == nil {
			return s.command().Start()
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("المتصفح الخاص ما فتح. جرّب مرة ثانية بعد شوي.")
}

// command starts the browser. Without the proxy it has no connection at all,
// and the profile is not the person's own, so it knows none of their accounts.
func (s session) command() *exec.Cmd {
	hidden := "--incognito"
	if strings.EqualFold(filepath.Base(s.Browser), "msedge.exe") {
		hidden = "--inprivate"
	}
	return exec.Command(s.Browser, append([]string{"--user-data-dir=" + s.Profile, hidden}, append(privateFlags(s.Proxy), "http://"+private.Home+"/")...)...)
}

func clean(profile string) {
	for range 20 { // the browser lets go of its files a moment after it ends
		if os.RemoveAll(profile) == nil {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	log.Print("private: the profile could not be removed")
}

// job is a group of processes that Windows ends together with us, also when we
// are killed.
type job windows.Handle

func newJob() (job, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	_, err = windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return job(h), err
}

func (j job) add(pid int) {
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(windows.Handle(j), h)
		windows.CloseHandle(h)
	}
	if err != nil {
		log.Print("private: ", err)
	}
}
