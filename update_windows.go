package main

import (
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runSetup starts a verified setup file. It stops this service, replaces the
// program and starts the service again, so nobody waits for it here.
func runSetup(path string) error {
	c := exec.Command(path, "/S")
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// launchForUsers starts the program for everyone who is signed in, with their
// own ordinary rights and not those of the service.
func launchForUsers(arg string) {
	var list *windows.WTS_SESSION_INFO
	var n uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &list, &n); err != nil {
		log.Print("sessions: ", err)
		return
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(list)))
	for _, s := range unsafe.Slice(list, n) {
		if s.State != windows.WTSActive && s.State != windows.WTSDisconnected || s.SessionID == 0 {
			continue
		}
		if err := launchIn(s.SessionID, arg); err != nil {
			log.Printf("session %d: %v", s.SessionID, err)
		}
	}
}

func launchIn(session uint32, arg string) error {
	var token windows.Token
	if err := windows.WTSQueryUserToken(session, &token); err != nil {
		return err
	}
	defer token.Close()
	var env *uint16
	if err := windows.CreateEnvironmentBlock(&env, token, false); err != nil {
		return err
	}
	defer windows.DestroyEnvironmentBlock(env)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	app, _ := windows.UTF16PtrFromString(exe)
	line, _ := windows.UTF16PtrFromString(strings.TrimSpace(`"` + exe + `" ` + arg))
	desk, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := windows.StartupInfo{Desktop: desk}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcessAsUser(token, app, line, nil, nil, false, windows.CREATE_UNICODE_ENVIRONMENT, env, nil, &si, &pi); err != nil {
		return err
	}
	windows.CloseHandle(pi.Thread)
	return windows.CloseHandle(pi.Process)
}
