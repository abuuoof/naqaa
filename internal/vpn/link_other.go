//go:build !windows

package vpn

import "errors"

func openLink() (link, error) { return nil, errors.New("only on Windows") }

// Remove takes the driver off the computer.
func Remove() error { return nil }

func seal(b []byte) ([]byte, error)   { return b, nil }
func unseal(b []byte) ([]byte, error) { return b, nil }
