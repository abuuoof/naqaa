package private

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"slices"
)

// Dial connects through Tor for a program that is not a browser. It fails
// while there is no private connection; it never connects openly.
func (p *Proxy) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" {
		return nil, errors.New("the private connection carries only TCP")
	}
	return p.dial(ctx, network, addr)
}

// SetMinutes chooses how often the address changes; 0 is never.
func (p *Proxy) SetMinutes(m int) error {
	if !slices.Contains(Minutes, m) {
		return errors.New("مدة غير صالحة")
	}
	b, _ := json.Marshal(settings{Minutes: m})
	if err := os.WriteFile(p.settings(), b, 0o600); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.st.Minutes = m
	p.plan()
	return nil
}
