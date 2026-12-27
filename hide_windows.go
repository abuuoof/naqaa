package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"naqaa/internal/private"
)

// Hiding the address of every browser: a process of the signed-in user keeps a
// private connection open and names it as the proxy in Windows' settings.
// What was there before is kept in the registry, so that whoever comes next
// can put it back: this process, the tray icon after a crash, or the uninstaller.

const (
	inetKey    = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	ownKey     = `Software\Naqaa`
	noProxyFor = "localhost;*.local;*.lan;*.home;*.internal;*.home.arpa;127.*;10.*;192.168.*;169.254.*;172.16.*;172.17.*;172.18.*;172.19.*;172.20.*;172.21.*;172.22.*;172.23.*;172.24.*;172.25.*;172.26.*;172.27.*;172.28.*;172.29.*;172.30.*;172.31.*;<local>"
)

// proxyBackup holds Windows' proxy settings; nil means that a value was not there.
type proxyBackup struct {
	Enable   *uint64 `json:"enable"`
	Server   *string `json:"server"`
	Override *string `json:"override"`
	Auto     *string `json:"auto"`
	Ours     string  `json:"ours"` // what we wrote as server
}

func text(k registry.Key, name string) *string {
	if v, _, err := k.GetStringValue(name); err == nil {
		return &v
	}
	return nil
}

func putText(k registry.Key, name string, v *string) error {
	if v != nil {
		return k.SetStringValue(name, *v)
	}
	if err := k.DeleteValue(name); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

// useProxy sends the user's programs through addr.
func useProxy(addr string) error {
	own, _, err := registry.CreateKey(registry.CURRENT_USER, ownKey, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer own.Close()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, inetKey, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer k.Close()
	b := proxyBackup{Server: text(k, "ProxyServer"), Override: text(k, "ProxyOverride"), Auto: text(k, "AutoConfigURL"), Ours: "http=" + addr + ";https=" + addr}
	if v, _, err := k.GetIntegerValue("ProxyEnable"); err == nil {
		b.Enable = &v
	}
	j, err := json.Marshal(b)
	if err != nil {
		return err
	}
	// First the way back, then the change.
	if err := own.SetStringValue("ProxyBackup", string(j)); err != nil {
		return err
	}
	list := noProxyFor
	if err := errors.Join(putText(k, "AutoConfigURL", nil), k.SetStringValue("ProxyServer", b.Ours), k.SetStringValue("ProxyOverride", list), k.SetDWordValue("ProxyEnable", 1)); err != nil {
		restoreProxy(registry.CURRENT_USER, "")
		return err
	}
	tellPrograms()
	return nil
}

// restoreProxy puts back the settings from before. user is empty, or the key
// of a user under HKEY_USERS with a backslash at the end.
func restoreProxy(root registry.Key, user string) {
	own, err := registry.OpenKey(root, user+ownKey, registry.ALL_ACCESS)
	if err != nil {
		return
	}
	defer own.Close()
	j, _, err := own.GetStringValue("ProxyBackup")
	if err != nil {
		return
	}
	var b proxyBackup
	k, err := registry.OpenKey(root, user+inetKey, registry.ALL_ACCESS)
	if err != nil {
		log.Print("proxy: ", err)
		return
	}
	defer k.Close()
	if err := json.Unmarshal([]byte(j), &b); err != nil {
		k.SetDWordValue("ProxyEnable", 0)
	} else if now := text(k, "ProxyServer"); now != nil && *now == b.Ours { // otherwise someone else has changed it since
		if b.Enable == nil {
			err = k.SetDWordValue("ProxyEnable", 0)
		} else {
			err = k.SetDWordValue("ProxyEnable", uint32(*b.Enable))
		}
		if err = errors.Join(err, putText(k, "ProxyServer", b.Server), putText(k, "ProxyOverride", b.Override), putText(k, "AutoConfigURL", b.Auto)); err != nil {
			log.Print("proxy: ", err)
			return // the backup stays for the next try
		}
	}
	own.DeleteValue("ProxyBackup")
	tellPrograms()
}

// forgetUsers removes every trace of hiding, for all users who are signed in.
func forgetUsers() {
	users, _ := registry.USERS.ReadSubKeyNames(-1)
	for _, u := range users {
		if strings.HasSuffix(u, "_Classes") {
			continue
		}
		restoreProxy(registry.USERS, u+`\`)
		registry.DeleteKey(registry.USERS, u+`\`+ownKey)
	}
}

var internetSetOption = windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")

// tellPrograms makes running browsers read the proxy settings again.
func tellPrograms() {
	internetSetOption.Call(0, 39, 0, 0) // INTERNET_OPTION_SETTINGS_CHANGED
	internetSetOption.Call(0, 37, 0, 0) // INTERNET_OPTION_REFRESH
}

func wantHide() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, ownKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("Hide")
	return err == nil && v == 1
}

func setHide(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, ownKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	v := uint32(0)
	if on {
		v = 1
	}
	return k.SetDWordValue("Hide", v)
}

func hideRunning() bool {
	n, _ := windows.UTF16PtrFromString(`Local\NaqaaHide`)
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, n)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

// keepHide starts the hiding process when it is wanted, and cleans up after one
// that ended without doing so itself.
func keepHide() {
	if hideRunning() {
		return
	}
	if wantHide() {
		spawn("--hide")
	} else {
		restoreProxy(registry.CURRENT_USER, "")
	}
}

func runHide() error {
	if !single("NaqaaHide") {
		return nil
	}
	logTo(appLog())
	restoreProxy(registry.CURRENT_USER, "") // a leftover would point to nothing
	defer restoreProxy(registry.CURRENT_USER, "")
	job, err := newJob()
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	p, tor, err := newPrivate(ctx, filepath.Join(userDir(), "hide"), "hide", job)
	if err != nil {
		setHide(false)
		return err
	}
	defer p.Close()
	go func() {
		for ctx.Err() == nil { // while it is gone the browsers wait; nothing goes around it
			tor()
			time.Sleep(5 * time.Second)
		}
	}()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, ownKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("HideAddress", p.Addr()); err != nil {
		return err
	}
	defer k.DeleteValue("HideAddress")

	used := false
	for n := 0; wantHide(); n++ {
		if !used && p.Snapshot().Phase == "ready" {
			if err := useProxy(p.Addr()); err != nil {
				setHide(false)
				return err
			}
			used = true
		}
		if n%30 == 0 && used { // tells the extension, and hears if it may go on
			if v, ok := askPrivate("", "hide"); ok && !v.On {
				setHide(false)
			}
		}
		time.Sleep(time.Second)
	}
	return nil
}

// hideState is what the page in the window shows.
type hideState struct {
	On bool `json:"on"`
	private.State
}

var quick = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}

func hide(action string) (hideState, error) {
	switch action {
	case "on", "off":
		if err := setHide(action == "on"); err != nil {
			return hideState{}, err
		}
		keepHide()
	}
	s := hideState{On: wantHide(), State: private.State{Phase: "starting"}}
	k, err := registry.OpenKey(registry.CURRENT_USER, ownKey, registry.QUERY_VALUE)
	if err != nil || !s.On {
		return s, nil
	}
	defer k.Close()
	addr := text(k, "HideAddress")
	if addr == nil || !hideRunning() {
		return s, nil
	}
	method, path := "GET", "state"
	if action == "new" {
		method, path = "POST", "new"
	}
	var data io.Reader
	if m, ok := strings.CutPrefix(action, "minutes:"); ok {
		method, path, data = "POST", "minutes", strings.NewReader(`{"minutes":`+m+`}`)
	}
	req, err := http.NewRequest(method, "http://"+*addr+"/api/"+path, data)
	if err != nil {
		return s, nil
	}
	req.Host = private.Home
	req.Header.Set("X-Naqaa", "1")
	r, err := quick.Do(req)
	if err != nil {
		return s, nil
	}
	defer r.Body.Close()
	json.NewDecoder(r.Body).Decode(&s.State)
	return s, nil
}
