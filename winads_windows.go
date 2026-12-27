package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

// Windows shows its own advertising, which no network filter can see. These
// are the same per-user switches that the Settings app changes.

type tweak struct {
	path, name string
	off        uint32 // the value that turns the advertising off
}

const (
	cdm      = `Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager`
	explorer = `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`
)

type winAd struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Note string `json:"note"`
	Off  bool   `json:"off"`
	set  []tweak
}

var winAds = []winAd{
	{ID: "start", Name: "اقتراحات قائمة ابدأ", Note: "التطبيقات المقترحة والتوصيات الدعائية في القائمة", set: []tweak{{cdm, "SubscribedContent-338388Enabled", 0}, {cdm, "SystemPaneSuggestionsEnabled", 0}, {explorer, "Start_IrisRecommendations", 0}}},
	{ID: "lock", Name: "إعلانات شاشة القفل", Note: "النصائح والعروض اللي تطلع فوق خلفية القفل", set: []tweak{{cdm, "SubscribedContent-338387Enabled", 0}, {cdm, "RotatingLockScreenOverlayEnabled", 0}}},
	{ID: "apps", Name: "تثبيت تطبيقات دعائية", Note: "ألعاب وتطبيقات ينزّلها ويندوز من نفسه", set: []tweak{{cdm, "SilentInstalledAppsEnabled", 0}, {cdm, "PreInstalledAppsEnabled", 0}, {cdm, "OemPreInstalledAppsEnabled", 0}}},
	{ID: "tips", Name: "النصائح والتنبيهات الدعائية", Note: "إشعارات «جرّب كذا» وصفحة الترحيب بعد التحديث", set: []tweak{{cdm, "SubscribedContent-338389Enabled", 0}, {cdm, "SubscribedContent-310093Enabled", 0}, {cdm, "SoftLandingEnabled", 0}, {`Software\Microsoft\Windows\CurrentVersion\UserProfileEngagement`, "ScoobeSystemSettingEnabled", 0}}},
	{ID: "settings", Name: "عروض داخل الإعدادات", Note: "المحتوى المقترح في تطبيق الإعدادات", set: []tweak{{cdm, "SubscribedContent-338393Enabled", 0}, {cdm, "SubscribedContent-353694Enabled", 0}, {cdm, "SubscribedContent-353696Enabled", 0}}},
	{ID: "explorer", Name: "إعلانات مستكشف الملفات", Note: "شريط OneDrive والعروض داخل المجلدات", set: []tweak{{explorer, "ShowSyncProviderNotifications", 0}}},
	{ID: "id", Name: "معرّف الإعلانات", Note: "رقم تستخدمه التطبيقات عشان تعرفك وتخصص لك إعلانات", set: []tweak{{`Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo`, "Enabled", 0}, {`Software\Microsoft\Windows\CurrentVersion\Privacy`, "TailoredExperiencesWithDiagnosticDataEnabled", 0}}},
}

func readTweak(t tweak) (uint32, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, t.path, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(t.name)
	return uint32(v), err == nil
}

func winAdsState() []winAd {
	out := append([]winAd(nil), winAds...)
	for i := range out {
		out[i].Off = true
		for _, t := range out[i].set {
			if v, ok := readTweak(t); !ok || v != t.off {
				out[i].Off = false
			}
		}
	}
	return out
}

// setWinAds turns one kind of Windows advertising off, or puts back exactly
// what was there before (nil means the value did not exist).
func setWinAds(id string, off bool) ([]winAd, error) {
	file := filepath.Join(userDir(), "windows-ads.json")
	before := map[string]*uint32{}
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &before)
	}
	for _, a := range winAds {
		if a.ID != id {
			continue
		}
		for _, t := range a.set {
			key := t.path + `\` + t.name
			k, _, err := registry.CreateKey(registry.CURRENT_USER, t.path, registry.QUERY_VALUE|registry.SET_VALUE)
			if err != nil {
				return nil, err
			}
			if off {
				if _, saved := before[key]; !saved {
					before[key] = nil
					if v, ok := readTweak(t); ok {
						before[key] = &v
					}
				}
				err = k.SetDWordValue(t.name, t.off)
			} else if v := before[key]; v != nil && *v != t.off {
				err = k.SetDWordValue(t.name, *v)
				delete(before, key)
			} else { // absent means Windows' own default, which is on
				if err = k.DeleteValue(t.name); errors.Is(err, registry.ErrNotExist) {
					err = nil
				}
				delete(before, key)
			}
			k.Close()
			if err != nil {
				return nil, err
			}
		}
		b, _ := json.Marshal(before)
		os.MkdirAll(filepath.Dir(file), 0o755)
		return winAdsState(), os.WriteFile(file, b, 0o644)
	}
	return nil, errors.New("unknown setting")
}
