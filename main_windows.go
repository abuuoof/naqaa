// Naqaa blocks advertising and tracking for a whole Windows computer.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"naqaa/internal/core"
	"naqaa/internal/netcfg"
	"naqaa/internal/vpn"
)

const serviceName = "Naqaa"

func dataDir() string {
	d := os.Getenv("ProgramData")
	if d == "" {
		d = `C:\ProgramData`
	}
	return filepath.Join(d, "Naqaa")
}

func main() {
	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	var err error
	switch mode {
	case "":
		err = runWindow()
	case "--tray":
		err = runTray()
	case "--private":
		err = runPrivate()
	case "--hide":
		err = runHide()
	case "--service":
		err = runService()
	case "--install-service":
		err = installService()
	case "--uninstall-service":
		err = uninstallService()
	case "--start-service":
		err = installService() // also repairs an installation that never got its service
	case "--stop-service":
		err = stopService()
	case "--restore":
		err = core.RestoreDNS(dataDir())
	default:
		err = fmt.Errorf("unknown option %s", mode)
	}
	if err != nil {
		logTo(appLog())
		log.Print(mode, ": ", err)
		if mode == "" || mode == "--private" || mode == "--hide" {
			alert(err.Error())
		}
		os.Exit(1)
	}
}

func alert(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("نقاء")
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONWARNING|windows.MB_SETFOREGROUND|0x00100000|0x00080000) // right-to-left
}

// appLog belongs to the window and the tray icon. They run with ordinary
// rights and may not write next to the log of the service.
func appLog() string { return filepath.Join(userDir(), "naqaa-app.log") }

// logTo appends to a small log file, starting over once it reaches 1 MB.
func logTo(p string) {
	os.MkdirAll(filepath.Dir(p), 0o755)
	if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
		os.Remove(p)
	}
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		log.SetOutput(f)
		debug.SetCrashOutput(f, debug.CrashOptions{})
	}
}

// ---- service

type service struct{}

func (service) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending, WaitHint: 30000}
	logTo(filepath.Join(dataDir(), "naqaa.log"))
	exe, err := os.Executable()
	if err != nil {
		log.Print(err)
		return true, 1
	}
	a, err := core.Start(core.Options{
		DataDir: dataDir(), DNS: []string{"127.0.0.1:53", "[::1]:53"}, HTTP: core.DefaultHTTP,
		Lists: listFiles, UI: uiFS(), Notes: noteFiles, Version: version, ManageOS: true,
		// Program Files, because ordinary programs cannot touch a file there.
		Setup: filepath.Join(filepath.Dir(exe), "Naqaa-update.exe"), Install: runSetup,
		Cover: phoneCover,
	})
	if err != nil {
		log.Print("start: ", err)
		core.RestoreDNS(dataDir())
		return true, 1
	}
	log.Printf("Naqaa %s is running", version)
	if restarted, window := a.Updated(); restarted {
		if window {
			go launchForUsers("")
		} else {
			go launchForUsers("--tray")
		}
	}
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for r := range req {
		switch r.Cmd {
		case svc.Interrogate:
			st <- r.CurrentStatus
		case svc.Stop, svc.Shutdown:
			st <- svc.Status{State: svc.StopPending, WaitHint: 20000}
			a.Stop()
			return false, 0
		}
	}
	return false, 0
}

func runService() error { return svc.Run(serviceName, service{}) }

func installService() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		s, err = m.CreateService(serviceName, exe, mgr.Config{
			DisplayName: "Naqaa ad blocker", Description: "Blocks advertising and tracking for the whole computer.",
			StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal,
		}, "--service")
		if err != nil {
			return fmt.Errorf("create service: %w", err)
		}
	}
	defer s.Close()
	// While we run, the computer depends on us for DNS: always come back.
	s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: time.Second},
		{Type: mgr.ServiceRestart, Delay: 2 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
	}, 3600)
	s.SetRecoveryActionsOnNonCrashFailures(true)
	return start(s)
}

func start(s *mgr.Service) error {
	if err := s.Start(); err != nil && err != windows.ERROR_SERVICE_ALREADY_RUNNING {
		return fmt.Errorf("start service: %w", err)
	}
	return wait(s, svc.Running)
}

func wait(s *mgr.Service, want svc.State) error {
	for i := 0; i < 300; i++ {
		q, err := s.Query()
		if err != nil {
			return err
		}
		if q.State == want {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("the service did not reach state %d", want)
}

// uninstallService leaves the computer as it was: DNS and firewall included.
func uninstallService() error {
	defer netcfg.ClearAppBlocks()
	forgetUsers()
	defer vpn.Remove() // after the service has ended
	defer core.RestoreDNS(dataDir())
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return nil
	}
	defer s.Close()
	s.Control(svc.Stop)
	// Deleting before waiting means nothing can start it again in between.
	if err := s.Delete(); err != nil {
		return err
	}
	return wait(s, svc.Stopped)
}

// stopService makes room for an update; the service stays registered.
func stopService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return nil
	}
	defer s.Close()
	s.Control(svc.Stop)
	return wait(s, svc.Stopped)
}

// ---- processes

// shell opens a file, link or program the way Explorer does.
func shell(verb, file, args string) error {
	v, _ := windows.UTF16PtrFromString(verb)
	f, _ := windows.UTF16PtrFromString(file)
	a, _ := windows.UTF16PtrFromString(args)
	return windows.ShellExecute(0, v, f, a, nil, windows.SW_SHOWNORMAL)
}

// single reports whether this is the only process holding the named mutex.
func single(name string) bool {
	n, _ := windows.UTF16PtrFromString(`Local\` + name)
	_, err := windows.CreateMutex(nil, false, n) // held until the process ends
	return err != windows.ERROR_ALREADY_EXISTS
}

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	findWindow          = user32.NewProc("FindWindowW")
	setForegroundWindow = user32.NewProc("SetForegroundWindow")
	showWindow          = user32.NewProc("ShowWindow")
	isIconic            = user32.NewProc("IsIconic")
	getDpiForSystem     = user32.NewProc("GetDpiForSystem")
	getSystemMetrics    = user32.NewProc("GetSystemMetrics")
	dwmSetAttribute     = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

func focusExisting() bool {
	c, _ := windows.UTF16PtrFromString("webview") // the class go-webview2 gives our window
	t, _ := windows.UTF16PtrFromString(windowTitle)
	h, _, _ := findWindow.Call(uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)))
	if h == 0 {
		return false
	}
	if min, _, _ := isIconic.Call(h); min != 0 {
		showWindow.Call(h, 9) // SW_RESTORE
	}
	setForegroundWindow.Call(h)
	return true
}

// spawn starts another copy of the program, which outlives this one.
func spawn(args ...string) error {
	exe, err := os.Executable()
	if err == nil {
		// Not os.StartProcess: on Windows it refuses to start anything
		// unless it is given all three standard files.
		c := exec.Command(exe, args...)
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
		if err = c.Start(); err == nil {
			return c.Process.Release()
		}
	}
	logTo(appLog())
	log.Printf("start %q: %v", args, err)
	return err
}

func safeLink(u string) bool {
	return strings.HasPrefix(u, "https://") && !strings.ContainsAny(u, "\" \r\n")
}
