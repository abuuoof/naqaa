package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"fyne.io/systray"
)

func runTray() error {
	if !single("NaqaaTray") {
		return nil
	}
	renewExtension()
	systray.Run(trayReady, nil)
	return nil
}

// renewExtension keeps the extension folder at our own version once the person
// has started to use it. The extension notices and reloads itself.
func renewExtension() {
	if _, err := os.Stat(filepath.Join(userDir(), "extension", "manifest.json")); err != nil {
		return
	}
	if _, err := extractExtension(); err != nil {
		logTo(appLog())
		log.Print("extension: ", err)
	}
}

// lookForUpdate asks for a new version. If one is known already it installs it.
func lookForUpdate() string {
	rt, ok := connect(0)
	if !ok {
		return "الخدمة متوقفة، افتح نقاء"
	}
	var s struct{ Update struct{ Latest string } }
	read := func(r *http.Response, err error) bool {
		if err != nil {
			return false
		}
		defer r.Body.Close()
		return json.NewDecoder(r.Body).Decode(&s) == nil
	}
	if read(call(rt, "GET", "state", nil)) && s.Update.Latest != "" {
		go call(rt, "POST", "upgrade", map[string]bool{"install": true})
		return "جاري التحديث…"
	}
	if !read(call(rt, "POST", "upgrade", map[string]bool{"install": false})) {
		return "ما قدرنا نتحقق، جرّب بعد شوي"
	}
	if s.Update.Latest != "" {
		return "حدّث إلى " + s.Update.Latest
	}
	return "عندك آخر نسخة " + version
}

func trayReady() {
	systray.SetIcon(iconOff)
	systray.SetTooltip("نقاء")
	info := systray.AddMenuItem("جاري الاتصال…", "")
	info.Disable()
	systray.AddSeparator()
	open := systray.AddMenuItem("افتح نقاء", "")
	hidden := systray.AddMenuItem("المتصفح الخاص", "يخفي عنوان IP")
	mask := systray.AddMenuItem("أخفِ IP كل المتصفحات", "")
	p15 := systray.AddMenuItem("أوقف الحجب 15 دقيقة", "")
	p60 := systray.AddMenuItem("أوقف الحجب ساعة", "")
	resume := systray.AddMenuItem("كمّل الحجب", "")
	resume.Hide()
	systray.AddSeparator()
	check := systray.AddMenuItem("تحقق من التحديثات", "نسختك "+version)
	quit := systray.AddMenuItem("أخفِ الأيقونة (الحماية تبقى)", "")

	window := func() {
		if err := spawn(); err != nil {
			go alert("ما قدرنا نفتح نافذة نقاء. افتحه من قائمة ابدأ.\n\n" + err.Error())
		}
	}
	systray.SetOnTapped(window)
	refresh := make(chan struct{}, 1)
	do := func(path string, body any) {
		if rt, ok := connect(0); ok {
			if r, err := call(rt, "POST", path, body); err == nil {
				r.Body.Close()
			} else {
				window() // the window asks for the PIN or says what is wrong
			}
		}
		select {
		case refresh <- struct{}{}:
		default:
		}
	}
	// Clicks are lost while nobody waits for them, so nothing slow runs here.
	go func() {
		for {
			select {
			case <-open.ClickedCh:
				window()
			case <-hidden.ClickedCh:
				spawn("--private")
			case <-mask.ClickedCh:
				go func() {
					if err := setHide(!wantHide()); err != nil {
						alert(err.Error())
					}
					select {
					case refresh <- struct{}{}:
					default:
					}
				}()
			case <-p15.ClickedCh:
				go do("pause", map[string]int{"minutes": 15})
			case <-p60.ClickedCh:
				go do("pause", map[string]int{"minutes": 60})
			case <-resume.ClickedCh:
				go do("protection", map[string]bool{"on": true})
			case <-check.ClickedCh:
				check.Disable()
				go func() {
					check.SetTitle(lookForUpdate())
					check.Enable()
				}()
			case <-quit.ClickedCh:
				systray.Quit()
			}
		}
	}()
	go func() {
		last := ""
		for {
			keepHide()
			if wantHide() {
				mask.SetTitle("أوقف إخفاء IP المتصفحات")
			} else {
				mask.SetTitle("أخفِ IP كل المتصفحات")
			}
			text, mode := "الخدمة متوقفة", "off"
			if rt, ok := connect(0); ok {
				if r, err := call(rt, "GET", "live?n=0", nil); err == nil {
					var v struct {
						Today  struct{ T, B int }
						Status struct{ Mode string }
					}
					json.NewDecoder(r.Body).Decode(&v)
					r.Body.Close()
					mode = v.Status.Mode
					switch mode {
					case "on":
						text = fmt.Sprintf("الحماية شغّالة، انحجب اليوم %d", v.Today.B)
					case "paused":
						text = "الحجب متوقف مؤقتًا"
					case "error":
						text = "الحماية تحتاج انتباهك، افتح نقاء"
					default:
						text = "الحماية مطفأة"
					}
				}
			}
			info.SetTitle(text)
			systray.SetTooltip("نقاء: " + text)
			if mode != last {
				last = mode
				if mode == "on" {
					systray.SetIcon(iconOn)
					resume.Hide()
					p15.Show()
					p60.Show()
				} else {
					systray.SetIcon(iconOff)
					resume.Show()
					p15.Hide()
					p60.Hide()
				}
			}
			select {
			case <-time.After(10 * time.Second):
			case <-refresh:
			}
		}
	}()
}
