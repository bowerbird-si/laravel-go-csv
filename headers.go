package csv

import (
	"net/http"
	"strings"
)

// DownloadHeaders implements League CSV HttpHeaders::forFileDownload.
func DownloadHeaders(filename, contentType string) (http.Header, error) {
	if contentType == "" || strings.ContainsAny(contentType, "\r\n\x00") {
		return nil, invalid("invalid content type")
	}
	if strings.ContainsAny(filename, "/\\\r\n\x00") {
		return nil, invalid("invalid download filename")
	}
	headers := make(http.Header)
	if filename == "" {
		return headers, nil
	}
	var fallback, extended strings.Builder
	const hex = "0123456789abcdef"
	for i := range len(filename) {
		b := filename[i]
		if b >= 32 && b < 127 && b != '%' {
			fallback.WriteByte(b)
		}
		if b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' ||
			strings.IndexByte("!#$&+-.^_`|~", b) >= 0 {
			extended.WriteByte(b)
		} else {
			extended.WriteByte('%')
			extended.WriteByte(hex[b>>4])
			extended.WriteByte(hex[b&15])
		}
	}
	name := fallback.String()
	disposition := "attachment; filename=\"" + strings.ReplaceAll(name, "\"", "\\\"") + "\""
	if filename != name {
		disposition += "; filename*=UTF-8''" + extended.String()
	}
	headers.Set("Content-Type", contentType)
	headers.Set("Content-Transfer-Encoding", "binary")
	headers.Set("Content-Description", "File Transfer")
	headers.Set("Content-Disposition", disposition)
	return headers, nil
}
