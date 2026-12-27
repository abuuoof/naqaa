package private

import (
	"bufio"
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const patience = 60 * time.Second // a start that takes longer gets a word of explanation

var (
	reListen   = regexp.MustCompile(`Opened Socks listener connection \(ready\) on (127\.0\.0\.1:\d+)`)
	reProgress = regexp.MustCompile(`Bootstrapped (\d+)%`)
)

// RunTor runs Tor until it ends or ctx is done, and keeps the proxy informed.
// prepare may adjust the process before it starts, started sees it afterwards.
func (p *Proxy) RunTor(ctx context.Context, exe string, prepare func(*exec.Cmd), started func(*os.Process)) {
	data := filepath.Join(p.opt.Data, "tor")
	if err := os.MkdirAll(data, 0o700); err != nil {
		p.Fail(err.Error())
		return
	}
	c := exec.CommandContext(ctx, exe,
		"-f", filepath.Join(data, "torrc"), "--ignore-missing-torrc", "--defaults-torrc", filepath.Join(data, "torrc-defaults"),
		"--DataDirectory", data, "--ClientOnly", "1", "--SocksPort", "127.0.0.1:auto",
		"--GeoIPFile", filepath.Join(p.opt.GeoIP, "geoip"), "--GeoIPv6File", filepath.Join(p.opt.GeoIP, "geoip6"),
		// We change routes ourselves, by name; Tor's own clock must not come first.
		"--MaxCircuitDirtiness", "3600", "--AvoidDiskWrites", "1", "--Log", "notice stdout")
	if prepare != nil {
		prepare(c)
	}
	out, err := c.StdoutPipe()
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		log.Print("tor: ", err)
		p.Fail("محرك Tor ما اشتغل. يمكن برنامج الحماية في جهازك منعه.")
		return
	}
	if started != nil {
		started(c.Process)
	}
	slow := time.AfterFunc(patience, p.Slow)
	p.follow(out)
	err = c.Wait()
	slow.Stop()
	if ctx.Err() == nil {
		log.Print("tor ended: ", err)
		p.Fail("انقطع الاتصال الخاص. الصفحات متوقفة عشان ما ينكشف عنوانك.")
	}
}

func (p *Proxy) follow(out io.Reader) {
	socks, last, up := "", "", false
	for sc := bufio.NewScanner(out); sc.Scan(); {
		line := sc.Text()
		if m := reListen.FindStringSubmatch(line); m != nil {
			socks = m[1]
		}
		if m := reProgress.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			if n < 100 {
				p.Progress(n)
			} else if socks != "" && !up {
				up = true
				go p.Ready(socks)
			}
		}
		if (strings.Contains(line, "[warn]") || strings.Contains(line, "[err]")) && line[min(len(line), 20):] != last {
			last = line[min(len(line), 20):]
			log.Print("tor: ", line)
		}
	}
}
