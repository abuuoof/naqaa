package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"naqaa/internal/core"
)

const windowTitle = "نقاء"

func userDir() string {
	d, err := os.UserCacheDir() // %LocalAppData%
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "Naqaa")
}

// connect finds the running service, waiting for it if it is just starting.
func connect(wait time.Duration) (core.Runtime, bool) {
	var rt core.Runtime
	for end := time.Now().Add(wait); ; time.Sleep(300 * time.Millisecond) {
		b, err := os.ReadFile(filepath.Join(dataDir(), "runtime.json"))
		if err == nil && json.Unmarshal(b, &rt) == nil {
			if r, err := call(rt, "GET", "state", nil); err == nil {
				r.Body.Close()
				return rt, true
			}
		}
		if time.Now().After(end) {
			return rt, false
		}
	}
}

var local = &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{Proxy: nil}}

func call(rt core.Runtime, method, path string, body any) (*http.Response, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(method, "http://"+rt.Addr+"/api/"+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Naqaa-Token", rt.Token)
	req.Header.Set("X-Naqaa", "1")
	r, err := local.Do(req)
	if err == nil && r.StatusCode != 200 {
		r.Body.Close()
		err = errors.New(r.Status)
	}
	return r, err
}

func runWindow() error {
	runtime.LockOSThread()
	if !single("NaqaaWindow") && focusExisting() {
		return nil
	}
	spawn("--tray") // a second tray exits by itself
	rt, ok := connect(4 * time.Second)
	if !ok {
		// Asks for administrator rights once, then the service is back.
		exe, _ := os.Executable()
		if err := shell("runas", exe, "--start-service"); err != nil {
			return errors.New("خدمة نقاء متوقفة، وتحتاج موافقتك لتشغيلها. افتح البرنامج مرة ثانية واضغط نعم.")
		}
		if rt, ok = connect(30 * time.Second); !ok {
			return errors.New("خدمة نقاء ما اشتغلت. أعد تشغيل الجهاز، وإذا استمرت المشكلة أعد تثبيت البرنامج.")
		}
	}
	url := "http://" + rt.Addr + "/?k=" + rt.Token
	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		return openAsApp(url)
	}

	dpi, _, _ := getDpiForSystem.Call()
	if dpi == 0 {
		dpi = 96
	}
	sw, _, _ := getSystemMetrics.Call(0)
	sh, _, _ := getSystemMetrics.Call(1)
	w, h := min(1240*dpi/96, sw*94/100), min(820*dpi/96, sh*88/100)
	v := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true, DataPath: filepath.Join(userDir(), "webview"),
		WindowOptions: webview2.WindowOptions{Title: windowTitle, Width: uint(w), Height: uint(h), IconId: 1, Center: true},
	})
	if v == nil {
		return openAsApp(url)
	}
	defer v.Destroy()
	v.SetSize(int(min(900*dpi/96, w)), int(min(600*dpi/96, h)), webview2.HintMin)

	v.Bind("nativeTheme", func(dark bool) {
		on := int32(0)
		if dark {
			on = 1
		}
		v.Dispatch(func() { dwmSetAttribute.Call(uintptr(v.Window()), 20, uintptr(unsafe.Pointer(&on)), 4) })
	})
	v.Bind("nativeOpen", func(u string) error {
		if !safeLink(u) {
			return errors.New("invalid link")
		}
		return shell("open", u, "")
	})
	v.Bind("nativeExtension", extractExtension)
	v.Bind("nativeExtensionFolder", func() error {
		p, err := extractExtension()
		if err != nil {
			return err
		}
		return shell("open", p, "")
	})
	v.Bind("nativeBrowser", openBrowser)
	v.Bind("nativeGuide", func(on bool) { v.Dispatch(func() { guide(v, on, int(dpi)) }) })
	v.Bind("nativePrivate", func() error { return spawn("--private") })
	v.Bind("nativeHide", hide)
	v.Bind("nativeWinAds", winAdsState)
	v.Bind("nativeWinAdsSet", setWinAds)
	v.Bind("nativeSave", saveSettings)
	v.Navigate(url)
	v.Run()
	return nil
}

// openAsApp is for the rare computer without the WebView2 runtime.
func openAsApp(url string) error {
	for _, b := range []string{"msedge.exe", "chrome.exe"} {
		if p := browserPath(b); p != "" {
			return shell("open", p, `--app="`+url+`"`)
		}
	}
	return shell("open", url, "")
}

func browserPath(exe string) string {
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		p, _, err := k.GetStringValue("")
		k.Close()
		if p = strings.Trim(p, `"`); err == nil && p != "" {
			return p
		}
	}
	return ""
}

// openBrowser opens an empty window of the chosen browser. Browsers refuse to
// open their extensions page for another program, so the person pastes it.
func openBrowser(id string) error {
	exe, ok := map[string]string{"chrome": "chrome.exe", "edge": "msedge.exe", "brave": "brave.exe"}[id]
	if !ok {
		return errors.New("unknown browser")
	}
	p := browserPath(exe)
	if p == "" {
		return errors.New("ما لقينا هذا المتصفح على جهازك")
	}
	return shell("open", p, "--new-window")
}

var (
	setWindowPos  = user32.NewProc("SetWindowPos")
	getWindowRect = user32.NewProc("GetWindowRect")
	beforeGuide   windows.Rect
)

// guide turns the window into a narrow strip above the browser, so that the
// steps stay in sight, and back.
func guide(v webview2.WebView, on bool, dpi int) {
	h := uintptr(v.Window())
	place := func(after uintptr, r windows.Rect) {
		setWindowPos.Call(h, after, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x0040) // SWP_SHOWWINDOW
	}
	if on {
		if beforeGuide.Right != 0 {
			return
		}
		getWindowRect.Call(h, uintptr(unsafe.Pointer(&beforeGuide)))
		v.SetSize(360*dpi/96, 480*dpi/96, webview2.HintMin)
		sw, _, _ := getSystemMetrics.Call(0)
		w, t := int32(400*dpi/96), int32(140*dpi/96)
		place(^uintptr(0), windows.Rect{Left: int32(sw) - w - 24, Top: t, Right: int32(sw) - 24, Bottom: t + int32(600*dpi/96)}) // HWND_TOPMOST
		return
	}
	if beforeGuide.Right == 0 {
		return
	}
	place(^uintptr(1), beforeGuide) // HWND_NOTOPMOST
	v.SetSize(900*dpi/96, 600*dpi/96, webview2.HintMin)
	beforeGuide = windows.Rect{}
}

// extractExtension unpacks the browser extension to a folder the user owns:
// the browser writes its rule index next to it.
func extractExtension() (string, error) {
	dir := filepath.Join(userDir(), "extension")
	mark := filepath.Join(userDir(), "extension.version")
	if b, err := os.ReadFile(mark); err == nil && string(b) == version {
		if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
			return dir, nil
		}
	}
	z, err := zip.NewReader(bytes.NewReader(extensionZip), int64(len(extensionZip)))
	if err != nil {
		return "", err
	}
	os.RemoveAll(dir)
	var last *zip.File
	for _, f := range z.File {
		if f.Name == "manifest.json" {
			last = f // a browser that sees it can count on all the rest
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) || f.FileInfo().IsDir() {
			continue
		}
		p := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		if err := extractFile(f, p); err != nil {
			return "", err
		}
	}
	if last == nil {
		return "", errors.New("the extension is incomplete")
	}
	if err := extractFile(last, filepath.Join(dir, last.Name)); err != nil {
		return "", err
	}
	return dir, os.WriteFile(mark, []byte(version), 0o644)
}

func extractFile(f *zip.File, path string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

// saveSettings writes an exported settings file to the desktop.
func saveSettings(text string) (string, error) {
	d, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return "", err
	}
	p := filepath.Join(d, "naqaa-settings.json")
	return p, os.WriteFile(p, []byte(text), 0o644)
}
