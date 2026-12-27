package main

import (
	"encoding/json"
	"fmt"
	"log"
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
		logTo("naqaa-app.log")
		log.Print("extension: ", err)
	}
}

func trayReady() {
	systray.SetIcon(iconOff)
	systray.SetTooltip("نقاء")
	info := systray.AddMenuItem("جاري الاتصال…", "")
	info.Disable()
	systray.AddSeparator()
	open := systray.AddMenuItem("افتح نقاء", "")
	p15 := systray.AddMenuItem("أوقف الحجب 15 دقيقة", "")
	p60 := systray.AddMenuItem("أوقف الحجب ساعة", "")
	resume := systray.AddMenuItem("كمّل الحجب", "")
	resume.Hide()
	systray.AddSeparator()
	quit := systray.AddMenuItem("أخفِ الأيقونة (الحماية تبقى)", "")

	systray.SetOnTapped(func() { spawn() })
	refresh := make(chan struct{}, 1)
	do := func(path string, body any) {
		if rt, ok := connect(0); ok {
			if r, err := call(rt, "POST", path, body); err == nil {
				r.Body.Close()
			}
		}
		select {
		case refresh <- struct{}{}:
		default:
		}
	}
	go func() {
		for {
			select {
			case <-open.ClickedCh:
				spawn()
			case <-p15.ClickedCh:
				do("pause", map[string]int{"minutes": 15})
			case <-p60.ClickedCh:
				do("pause", map[string]int{"minutes": 60})
			case <-resume.ClickedCh:
				do("protection", map[string]bool{"on": true})
			case <-quit.ClickedCh:
				systray.Quit()
			}
		}
	}()
	go func() {
		last := ""
		for {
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
