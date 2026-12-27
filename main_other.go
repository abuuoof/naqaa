//go:build !windows

// On a development machine this runs the engine and serves the interface
// without touching any network settings.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"

	"naqaa/internal/core"
	"naqaa/internal/resolver"
)

func main() {
	data := flag.String("data", "dev-data", "data directory")
	dns := flag.String("dns", "127.0.0.1:5353", "DNS address")
	web := flag.String("http", core.DefaultHTTP, "interface address")
	up := flag.String("upstream", "", "use this plain DNS server for everything")
	flag.Parse()
	o := core.Options{DataDir: *data, DNS: []string{*dns}, HTTP: *web, Lists: listFiles, UI: uiFS(), Notes: noteFiles, Version: version}
	if *up != "" {
		o.Upstream = resolver.NewPlain("dev", *up)
	}
	a, err := core.Start(o)
	if err != nil {
		log.Fatal(err)
	}
	var rt core.Runtime
	b, _ := os.ReadFile(filepath.Join(*data, "runtime.json"))
	json.Unmarshal(b, &rt)
	fmt.Printf("http://%s/?k=%s\n", rt.Addr, rt.Token)
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	<-c
	a.Stop()
}
