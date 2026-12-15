//go:build !unix

package laravelcsv

import (
	"os"

	"github.com/bowerbird-si/laravel-go-csv"
)

func openUploadFile(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, csv.ErrUnavailableStream
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !os.SameFile(info, opened) {
		file.Close()
		return nil, csv.ErrUnavailableStream
	}
	return file, nil
}
