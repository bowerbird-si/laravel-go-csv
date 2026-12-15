package laravelcsv

import (
	"fmt"
	"io"
	"os"

	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-csv"
)

// FromUpload opens a Laravel multipart upload as a replayable League CSV
// Reader::from source, buffering at most [csv.Limits.MaxInputBytes] when set.
// See [ExampleFromUpload].
func FromUpload(upload *web.Upload, opts ...csv.ReaderOption) (*csv.Reader, error) {
	return From(nil).FromUpload(upload, opts...)
}

// FromUpload buffers a League CSV upload with the application's reader
// settings. Options override those defaults. The temporary file is closed
// before returning.
func (s *Service) FromUpload(upload *web.Upload, opts ...csv.ReaderOption) (*csv.Reader, error) {
	file, err := openUpload(upload)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return csv.NewReaderFromReader(file, s.config.readerOptions(opts)...)
}

// StreamFromUpload opens a Laravel multipart upload as a single-pass League CSV
// Reader::fromStream source. Close the returned handle after iteration and
// finish reading before Laravel removes the upload at the end of the response.
func StreamFromUpload(upload *web.Upload, opts ...csv.ReaderOption) (*csv.Reader, io.Closer, error) {
	return From(nil).StreamFromUpload(upload, opts...)
}

// StreamFromUpload streams a League CSV upload using the application's reader
// settings. Options override those defaults. The caller closes the handle.
func (s *Service) StreamFromUpload(upload *web.Upload, opts ...csv.ReaderOption) (*csv.Reader, io.Closer, error) {
	file, err := openUpload(upload)
	if err != nil {
		return nil, nil, err
	}
	var reader *csv.Reader
	defer func() {
		if reader == nil {
			file.Close()
		}
	}()
	reader, err = csv.NewStreamReader(file, s.config.readerOptions(opts)...)
	if err != nil {
		return nil, nil, err
	}
	return reader, file, nil
}

func openUpload(upload *web.Upload) (*os.File, error) {
	if upload == nil {
		return nil, fmt.Errorf("%w: nil upload", csv.ErrUnavailableStream)
	}
	file, err := openUploadFile(upload.Path())
	if err != nil {
		return nil, fmt.Errorf("%w: open upload: %w", csv.ErrUnavailableStream, err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("%w: inspect upload: %w", csv.ErrUnavailableStream, err)
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, csv.ErrUnavailableStream
	}
	return file, nil
}
