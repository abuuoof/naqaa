package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"naqaa/internal/phone"
	"naqaa/internal/private"
)

// Cover is a connection that hides this computer's address, for the phones.
type Cover interface {
	Dial(ctx context.Context, network, addr string) (net.Conn, error)
	Snapshot() private.State
	Change(asked bool)
	SetMinutes(int) error
	Close()
}

type phoneLink interface {
	State() phone.State
	Events(id string, seq uint64) []phone.Event
	SetHidden(bool) error
	Approve() string
	Clear()
	Logout(context.Context) error
	Close()
}

// startPhones is replaced in tests.
var startPhones = func(o phone.Options) (phoneLink, error) {
	l, err := phone.Start(o)
	if err != nil {
		return nil, err // not l, which would be a nil that does not look like one
	}
	return l, nil
}

// phones is the connection to the owner's phones, while it is switched on.
type phones struct {
	turn  sync.Mutex // one change at a time
	mu    sync.Mutex
	link  phoneLink
	cover Cover
	err   string
}

func (a *App) phonesDir() string { return a.path("phones") }

// startPhoneLink runs when the service starts and when the owner switches the phones on.
func (a *App) startPhoneLink() error {
	a.ph.turn.Lock()
	defer a.ph.turn.Unlock()
	a.ph.mu.Lock()
	running := a.ph.link != nil
	a.ph.mu.Unlock()
	if running {
		return nil
	}
	select {
	case <-a.stop:
		return nil // the service is ending
	default:
	}
	o := phone.Options{Dir: a.phonesDir(), Name: "naqaa", Keep: func() bool { return a.config().KeepLog },
		Blocked: func(host string) bool { return !a.isPaused() && a.dns.Policy().Engine.Check(host).Blocked }}
	if a.opt.Cover != nil {
		o.Hidden = func(ctx context.Context, network, addr string) (net.Conn, error) {
			a.ph.mu.Lock()
			c := a.ph.cover
			a.ph.mu.Unlock()
			if c == nil {
				return nil, errors.New("no private connection")
			}
			return c.Dial(ctx, network, addr)
		}
	}
	l, err := startPhones(o)
	a.ph.mu.Lock()
	a.ph.link, a.ph.err = l, ""
	if err != nil {
		a.ph.link, a.ph.err = nil, "ما اشتغل ربط الهواتف: "+shorten(err)
	}
	a.ph.mu.Unlock()
	if err != nil {
		log.Print("phones: ", err)
		return err
	}
	if l.State().Hidden {
		if err := a.startCover(); err != nil {
			log.Print("phones: ", err) // they stay offline, not exposed
		}
	}
	return nil
}

func (a *App) startCover() error {
	if a.opt.Cover == nil {
		return errors.New("إخفاء IP غير متوفر في هذه النسخة")
	}
	a.ph.mu.Lock()
	defer a.ph.mu.Unlock()
	if a.ph.cover != nil {
		return nil
	}
	c, err := a.opt.Cover(a.path("phones-cover"))
	if err == nil {
		a.ph.cover = c
	}
	return err
}

func (a *App) stopCover() {
	a.ph.mu.Lock()
	c := a.ph.cover
	a.ph.cover = nil
	a.ph.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

func (a *App) stopPhoneLink() {
	a.ph.turn.Lock()
	defer a.ph.turn.Unlock()
	a.ph.mu.Lock()
	l := a.ph.link
	a.ph.link, a.ph.err = nil, ""
	a.ph.mu.Unlock()
	if l != nil {
		l.Close()
	}
	a.stopCover()
}

func (a *App) phoneLink() (phoneLink, error) {
	a.ph.mu.Lock()
	defer a.ph.mu.Unlock()
	if a.ph.link == nil {
		return nil, errors.New("ربط الهواتف مطفأ")
	}
	return a.ph.link, nil
}

func (a *App) phonesState() map[string]any {
	on := a.config().Phones
	a.ph.mu.Lock()
	l, c, e := a.ph.link, a.ph.cover, a.ph.err
	a.ph.mu.Unlock()
	v := map[string]any{"on": on, "error": e, "canHide": a.opt.Cover != nil, "link": nil, "cover": nil}
	if l != nil {
		v["link"], v["approve"] = l.State(), l.Approve()
	}
	if c != nil {
		v["cover"] = c.Snapshot()
	}
	return v
}

type handler = func(string, func(*http.Request) (any, error))

// phoneRoutes adds the phones to the local API. own needs the PIN, if there is one.
func (a *App) phoneRoutes(get, own handler) {
	get("phones", func(*http.Request) (any, error) { return a.phonesState(), nil })
	get("phones/log", func(r *http.Request) (any, error) {
		l, err := a.phoneLink()
		if err != nil {
			return nil, err
		}
		var seq uint64
		fmt.Sscan(r.URL.Query().Get("since"), &seq)
		return map[string]any{"events": l.Events(r.URL.Query().Get("id"), seq)}, nil
	})
	own("phones", func(r *http.Request) (any, error) {
		var p struct{ On bool }
		if err := body(r, &p); err != nil {
			return nil, err
		}
		if err := a.change(func(c *Config) error { c.Phones = p.On; return nil }); err != nil {
			return nil, err
		}
		if p.On {
			a.startPhoneLink() // the page shows what went wrong
		} else {
			a.stopPhoneLink()
		}
		return a.phonesState(), nil
	})
	own("phones/hide", func(r *http.Request) (any, error) {
		var p struct {
			On      *bool
			Minutes *int
			Change  bool
		}
		if err := body(r, &p); err != nil {
			return nil, err
		}
		l, err := a.phoneLink()
		if err != nil {
			return nil, err
		}
		if p.On != nil && *p.On {
			if err := a.startCover(); err != nil {
				return nil, err
			}
		}
		if p.On != nil {
			if err := l.SetHidden(*p.On); err != nil {
				return nil, err
			}
			if !*p.On {
				a.stopCover()
			}
		}
		a.ph.mu.Lock()
		c := a.ph.cover
		a.ph.mu.Unlock()
		if c != nil && p.Minutes != nil {
			if err := c.SetMinutes(*p.Minutes); err != nil {
				return nil, err
			}
		}
		if c != nil && p.Change {
			go c.Change(true)
		}
		return a.phonesState(), nil
	})
	own("phones/clear", func(*http.Request) (any, error) {
		if l, err := a.phoneLink(); err == nil {
			l.Clear()
		}
		return nil, nil
	})
	own("phones/logout", func(r *http.Request) (any, error) {
		l, err := a.phoneLink()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if err := l.Logout(ctx); err != nil {
			return nil, errors.New("ما قدرنا نطلع من الحساب: " + shorten(err))
		}
		if err := a.change(func(c *Config) error { c.Phones = false; return nil }); err != nil {
			return nil, err
		}
		a.stopPhoneLink()
		if err := os.RemoveAll(a.phonesDir()); err != nil {
			return nil, err
		}
		return a.phonesState(), nil
	})
}
