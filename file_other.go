//go:build !unix

package csv

import "os"

func openInput(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrUnavailableStream
	}
	return os.Open(path)
}
