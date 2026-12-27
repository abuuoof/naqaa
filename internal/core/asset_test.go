package core

import (
	"os"

	"naqaa/internal/filter"
)

func openAsset(id string) (*filter.List, error) {
	f, err := os.Open("../../assets/lists/" + id + ".gz")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return filter.ParseGzip(id, f)
}
