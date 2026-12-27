// Command fakedns answers every A query with one address, for offline tests.
package main

import (
	"os"

	"github.com/miekg/dns"
)

func main() {
	dns.HandleFunc(".", func(w dns.ResponseWriter, q *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(q)
		if q.Question[0].Qtype == dns.TypeA {
			rr, _ := dns.NewRR(q.Question[0].Name + " 300 IN A 93.184.216.34")
			m.Answer = []dns.RR{rr}
		}
		w.WriteMsg(m)
	})
	panic((&dns.Server{Addr: os.Args[1], Net: "udp"}).ListenAndServe())
}
