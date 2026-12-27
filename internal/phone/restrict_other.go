//go:build !windows

package phone

func restrict(string) error { return nil } // the directory's mode is enough
