package core

import (
	"strings"
	"testing"
	"time"
)

func TestPIN(t *testing.T) {
	a := start(t, t.TempDir())
	defer a.Stop()
	head := map[string]string{"X-Naqaa-Token": a.token, "X-Naqaa": "1"}
	post := func(path, body string) int { c, _ := do(t, a, "POST", "/api/"+path, body, head); return c }

	for _, bad := range []string{"123", "123456789", "12a4", "١٢٣٤"} {
		if post("pin", `{"pin":"`+bad+`"}`) != 400 {
			t.Error("accepted ", bad)
		}
	}
	if c := post("pin", `{"pin":"4821"}`); c != 200 {
		t.Fatal(c)
	}
	for path, body := range map[string]string{
		"protection": `{"on":false}`, "pause": `{"minutes":5}`, "config": `{"safeSearch":true}`, "rule": `{"domain":"a.com","action":"allow"}`,
		"custom": `{"url":"https://a.com/x"}`, "import": `{}`, "reset": `{}`, "pin": `{"pin":""}`, "clear": `{}`, "app": `{}`,
	} {
		if c := post(path, body); c != 423 {
			t.Errorf("%s without the PIN: %d", path, c)
		}
	}
	for _, path := range []string{"state", "export"} {
		_, v := do(t, a, "GET", "/api/"+path, "", head)
		if c, ok := v["config"].(map[string]any); ok {
			v = c
		}
		if v["pin"] != nil {
			t.Error(path, " shows the PIN hash")
		}
	}
	if strings.Contains(a.config().PIN, "4821") {
		t.Error("the PIN is stored in the clear")
	}
	if post("unlock", `{"pin":"0000"}`) != 400 || post("pause", `{"minutes":5}`) != 423 {
		t.Error("a wrong PIN opened it")
	}
	if post("unlock", `{"pin":"4821"}`) != 200 || post("pause", `{"minutes":5}`) != 200 {
		t.Error("the right PIN did not open it")
	}
	post("lock", `{}`)
	if post("pause", `{"minutes":0}`) != 423 {
		t.Error("still open")
	}
	for range pinTries {
		post("unlock", `{"pin":"0000"}`)
	}
	if post("unlock", `{"pin":"4821"}`) == 200 {
		t.Error("guessing is not slowed down")
	}
	a.pinLast = time.Now().Add(-2 * pinWait)
	if post("unlock", `{"pin":"4821"}`) != 200 || post("reset", `{}`) != 200 || a.config().PIN == "" {
		t.Error("reset must keep the PIN")
	}
}

func TestCheckHost(t *testing.T) {
	a := start(t, t.TempDir())
	defer a.Stop()
	head := map[string]string{"X-Naqaa-Token": a.token, "X-Naqaa": "1"}
	do(t, a, "POST", "/api/rule", `{"domain":"ads.test","action":"block"}`, head)
	if _, v := do(t, a, "GET", "/api/check?host=x.ads.test", "", head); v["blocked"] != true || v["source"] != "user" {
		t.Error(v)
	}
	if c, _ := do(t, a, "GET", "/api/check?host=nonsense", "", head); c != 400 {
		t.Error(c)
	}
}
