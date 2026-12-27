package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func shortSpeed(t *testing.T, servers ...speedServer) {
	s, d, u := speedServers, speedDown, speedUp
	t.Cleanup(func() { speedServers, speedDown, speedUp = s, d, u })
	speedServers, speedDown, speedUp = servers, time.Second, time.Second
}

func fakeSpeed(t *testing.T, downOK, upOK bool) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && !downOK || r.Method == "POST" && !upOK {
			w.WriteHeader(403)
			return
		}
		if r.Method == "POST" {
			io.Copy(io.Discard, r.Body)
			return
		}
		w.Write(make([]byte, 1<<20))
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestSpeedNextServer(t *testing.T) {
	refuses := fakeSpeed(t, false, false)
	noUpload := fakeSpeed(t, true, false)
	works := fakeSpeed(t, true, true)
	a := &App{client: http.DefaultClient}
	run := func(hosts ...string) (speedResult, error) {
		var s []speedServer
		for _, h := range hosts {
			s = append(s, speedServer{h, h, "/down", "/up"})
		}
		shortSpeed(t, s...)
		j := &job{}
		err := a.jobSpeed(context.Background(), j, nil)
		return j.data.(speedResult), err
	}
	for _, first := range []string{refuses, noUpload} {
		r, err := run(first, works)
		if err != nil || r.Down <= 0 || r.Up <= 0 || r.Server != works {
			t.Errorf("%+v %v", r, err)
		}
	}
	if _, err := run(refuses, refuses); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("all refuse: %v", err)
	}
}

// TestSpeedServers measures with each real server.
func TestSpeedServers(t *testing.T) {
	if os.Getenv("NAQAA_ONLINE") == "" {
		t.Skip("needs the internet")
	}
	for _, s := range speedServers {
		t.Run(s.name, func(t *testing.T) {
			shortSpeed(t, s)
			j := &job{}
			err := (&App{client: http.DefaultClient, opt: Options{Version: "test"}}).jobSpeed(context.Background(), j, nil)
			r := j.data.(speedResult)
			t.Logf("down %.0f up %.0f Mbps, %v", r.Down, r.Up, err)
			if err != nil {
				t.Fail()
			}
		})
	}
}
