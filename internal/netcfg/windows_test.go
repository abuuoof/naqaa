//go:build windows

package netcfg

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestBackupAndOfflineRestore(t *testing.T) {
	const a, b = "{11111111-1111-1111-1111-111111111111}", "{22222222-2222-2222-2222-222222222222}"
	set := func(id, v string) {
		k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, tcpip4+id, registry.ALL_ACCESS)
		if err != nil {
			t.Fatal(err)
		}
		k.SetStringValue("NameServer", v)
		k.Close()
		t.Cleanup(func() { registry.DeleteKey(registry.LOCAL_MACHINE, tcpip4+id) })
	}
	set(a, "9.9.9.9,127.0.0.1")
	set(b, "")
	if got := ReadBackup(Adapter{GUID: a}); got.V4 != "9.9.9.9" {
		t.Errorf("backup %+v", got)
	}
	set(a, "127.0.0.1")
	set(b, "127.0.0.1")
	RestoreOffline(map[string]Backup{a: {V4: "9.9.9.9"}})
	if got := regString(tcpip4+a, "NameServer"); got != "9.9.9.9" {
		t.Errorf("manual DNS: %q", got)
	}
	if got := regString(tcpip4+b, "NameServer"); got != "" {
		t.Errorf("automatic DNS: %q", got)
	}
}
