package core

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"naqaa/internal/phone"
	"naqaa/internal/private"
)

type fakeLink struct {
	o      phone.Options
	hidden bool
	calls  *[]string
}

func (f *fakeLink) State() phone.State {
	return phone.State{Phase: "ready", Hidden: f.hidden, Phones: []phone.Phone{{ID: "p1", Name: "my-iphone"}}}
}
func (f *fakeLink) Events(id string, seq uint64) []phone.Event {
	return []phone.Event{{Seq: seq + 1, Host: id}}
}
func (f *fakeLink) SetHidden(on bool) error      { f.hidden = on; return nil }
func (f *fakeLink) Approve() string              { return "https://approve.test" }
func (f *fakeLink) Clear()                       { *f.calls = append(*f.calls, "clear") }
func (f *fakeLink) Logout(context.Context) error { *f.calls = append(*f.calls, "logout"); return nil }
func (f *fakeLink) Close()                       { *f.calls = append(*f.calls, "close") }

type fakeCover struct{ calls *[]string }

func (c fakeCover) Dial(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("through the cover")
}
func (c fakeCover) Snapshot() private.State { return private.State{Phase: "ready", IP: "192.0.2.7"} }
func (c fakeCover) Change(bool)             {}
func (c fakeCover) SetMinutes(m int) error {
	if m != 5 {
		return errors.New("minutes")
	}
	return nil
}
func (c fakeCover) Close() { *c.calls = append(*c.calls, "uncover") }

func TestPhones(t *testing.T) {
	var calls []string
	var link *fakeLink
	old := startPhones
	t.Cleanup(func() { startPhones = old })
	fail := true
	startPhones = func(o phone.Options) (phoneLink, error) {
		if fail {
			return nil, errors.New("no network")
		}
		link = &fakeLink{o: o, calls: &calls}
		return link, nil
	}
	a := start(t, t.TempDir())
	a.opt.Cover = func(string) (Cover, error) { return fakeCover{&calls}, nil }
	head := map[string]string{"X-Naqaa-Token": a.token, "X-Naqaa": "1"}
	post := func(path, body string) (int, map[string]any) { return do(t, a, "POST", "/api/"+path, body, head) }

	if code, _ := do(t, a, "GET", "/api/phones", "", nil); code != 403 {
		t.Errorf("without a token: %d", code)
	}
	if code, v := do(t, a, "GET", "/api/phones", "", head); code != 200 || v["on"] != false || v["link"] != nil {
		t.Errorf("off: %d %v", code, v)
	}
	if code, _ := post("phones/hide", `{"on":true}`); code != 400 {
		t.Errorf("hiding while off: %d", code)
	}
	if _, v := post("phones", `{"on":true}`); v["link"] != nil || !strings.Contains(v["error"].(string), "no network") {
		t.Errorf("a failed start: %v", v)
	}
	post("phones", `{"on":false}`)
	fail = false
	if _, v := post("phones", `{"on":true}`); v["link"] == nil || v["error"] != "" || v["approve"] != "https://approve.test" {
		t.Errorf("on: %v", v)
	}
	if !a.config().Phones {
		t.Error("the choice was not saved")
	}

	// Nothing goes out while there is no cover, and through it once there is.
	if _, err := link.o.Hidden(context.Background(), "tcp", "x:1"); err == nil || !strings.Contains(err.Error(), "no private") {
		t.Errorf("uncovered: %v", err)
	}
	if code, v := post("phones/hide", `{"on":true,"minutes":5,"change":true}`); code != 200 || !link.hidden || v["cover"] == nil {
		t.Errorf("hide: %d %v", code, v)
	}
	if _, err := link.o.Hidden(context.Background(), "tcp", "x:1"); err == nil || !strings.Contains(err.Error(), "through the cover") {
		t.Errorf("covered: %v", err)
	}
	if code, _ := post("phones/hide", `{"minutes":7}`); code != 400 {
		t.Errorf("bad minutes: %d", code)
	}
	if _, v := do(t, a, "GET", "/api/phones/log?id=p1&since=4", "", head); v["events"].([]any)[0].(map[string]any)["seq"] != 5.0 {
		t.Errorf("log: %v", v)
	}

	// Naqaa's rules reach the phones, and a reset does not cut them off.
	post("rule", `{"domain":"bad.test","action":"block"}`)
	if !link.o.Blocked("bad.test") || link.o.Blocked("good.test") {
		t.Error("the rules do not reach the phones")
	}
	post("reset", `{}`)
	if !a.config().Phones {
		t.Error("a reset switched the phones off")
	}

	post("phones/clear", `{}`)
	if code, v := post("phones/logout", `{}`); code != 200 || v["on"] != false || v["link"] != nil || v["cover"] != nil {
		t.Errorf("logout: %d %v", code, v)
	}
	if got := strings.Join(calls, " "); got != "clear logout close uncover" {
		t.Errorf("calls: %s", got)
	}

	// The end of the service ends the link.
	post("phones", `{"on":true}`)
	calls = nil
	a.Stop()
	if strings.Join(calls, " ") != "close" {
		t.Errorf("at the end: %v", calls)
	}
}
