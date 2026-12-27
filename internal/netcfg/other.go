//go:build !windows

package netcfg

import (
	"errors"
	"net"
	"time"
)

// These stand-ins let the engine and the interface run on a development
// machine. They never change its network settings.

func Adapters() ([]Adapter, error) { return nil, nil }

func ReadBackup(Adapter) Backup { return Backup{} }

func PointToSelf(Adapter, bool) error { return errors.New("only supported on Windows") }

func Restore(Adapter, Backup) error { return nil }

func RestoreOffline(map[string]Backup) {}

func AutoServers(Adapter) []string { return nil }

func FlushCache() {}

func Connections() ([]Conn, error) { return nil, nil }

func SetAppBlocked(string, bool) error { return errors.New("only supported on Windows") }

func ClearAppBlocks() {}

func UserDirs() []string { return nil }

// Ping measures a TCP handshake, because raw ICMP needs root here.
func Ping(ip string, timeout time.Duration) (float64, error) {
	t := time.Now()
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, "443"), timeout)
	if err != nil {
		return 0, err
	}
	c.Close()
	return float64(time.Since(t).Microseconds()) / 1000, nil
}
