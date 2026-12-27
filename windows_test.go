//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestWinAdsRoundTrip(t *testing.T) {
	t.Setenv("LocalAppData", t.TempDir())
	k, _, err := registry.CreateKey(registry.CURRENT_USER, cdm, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	k.SetDWordValue("SubscribedContent-338388Enabled", 1)
	k.DeleteValue("SystemPaneSuggestionsEnabled")
	if _, err := setWinAds("start", true); err != nil {
		t.Fatal(err)
	}
	for _, a := range winAdsState() {
		if a.ID == "start" && !a.Off {
			t.Error("still on")
		}
	}
	if _, err := setWinAds("start", false); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := k.GetIntegerValue("SubscribedContent-338388Enabled"); v != 1 {
		t.Errorf("value not restored: %d", v)
	}
	if _, _, err := k.GetIntegerValue("SystemPaneSuggestionsEnabled"); err != registry.ErrNotExist {
		t.Errorf("value that never existed was left behind: %v", err)
	}
}

func TestExtractExtension(t *testing.T) {
	t.Setenv("LocalAppData", t.TempDir())
	dir, err := extractExtension()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"manifest.json", "background.js", "filters/declarative/ruleset_2/ruleset_2.json"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Error(err)
		}
	}
}
