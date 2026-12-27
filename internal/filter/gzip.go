package filter

import (
	"compress/gzip"
	"io"
)

// ParseGzip parses a gzip-compressed list.
func ParseGzip(id string, r io.Reader) (*List, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	return Parse(id, z)
}
