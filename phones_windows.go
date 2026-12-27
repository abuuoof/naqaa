package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"naqaa/internal/core"
	"naqaa/internal/private"
)

type phoneTor struct {
	*private.Proxy
	stop context.CancelFunc
	done chan struct{}
}

// Close ends Tor and waits, so that the next one finds its files free.
func (t phoneTor) Close() {
	t.stop()
	<-t.done
	t.Proxy.Close()
}

// phoneCover starts a Tor of its own for the phones. It belongs to the service,
// so that it works while nobody is signed in to Windows.
func phoneCover(dir string) (core.Cover, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	tor := filepath.Join(filepath.Dir(exe), "tor")
	if _, err := os.Stat(filepath.Join(tor, "tor.exe")); err != nil {
		return nil, errors.New("محرك Tor ناقص. أعد تثبيت نقاء، وإذا رجعت المشكلة شوف برنامج الحماية في جهازك.")
	}
	p, err := private.Start(private.Options{Data: dir, GeoIP: tor, Page: uiFS(), Retry: func() {}})
	if err != nil {
		return nil, err
	}
	job, err := newJob() // Windows ends Tor with it if the service is killed
	if err != nil {
		p.Close()
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	t := phoneTor{p, stop, make(chan struct{})}
	go func() {
		defer close(t.done)
		defer windows.CloseHandle(windows.Handle(job))
		for wait := 5 * time.Second; ctx.Err() == nil; wait = min(2*wait, 5*time.Minute) {
			began := time.Now()
			p.RunTor(ctx, filepath.Join(tor, "tor.exe"), func(c *exec.Cmd) {
				c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, HideWindow: true}
			}, func(t *os.Process) { job.add(t.Pid) })
			if time.Since(began) > 10*time.Minute {
				wait = 5 * time.Second
			}
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
		}
	}()
	return t, nil
}
