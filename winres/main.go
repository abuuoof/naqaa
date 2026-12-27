// Command winres writes the Windows resources: icon, manifest and version.
package main

import (
	"os"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	f, err := os.Open("assets/app.ico")
	must(err)
	icon, err := winres.LoadICO(f)
	must(err)
	rs := winres.ResourceSet{}
	must(rs.SetIcon(winres.ID(1), icon))
	rs.SetManifest(winres.AppManifest{
		ExecutionLevel: winres.AsInvoker, DPIAwareness: winres.DPIPerMonitorV2, Compatibility: winres.Win10AndAbove, UseCommonControlsV6: true,
	})
	vi := version.Info{}
	vi.SetFileVersion(os.Getenv("VERSION") + ".0")
	vi.SetProductVersion(os.Getenv("VERSION") + ".0")
	must(vi.Set(version.LangDefault, version.ProductName, "Naqaa"))
	must(vi.Set(version.LangDefault, version.FileDescription, "Naqaa ad blocker"))
	rs.SetVersionInfo(vi)
	out, err := os.Create("rsrc_windows_amd64.syso")
	must(err)
	defer out.Close()
	must(rs.WriteObject(out, winres.ArchAMD64))
}
