package gateway

import (
	"compress/flate"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// maxBody caps a request body, after decompression.
const maxBody = 64 << 20

// readBody reads a request's body, undoing its Content-Encoding: Codex
// sends its Responses requests zstd-compressed. The header is dropped, so
// what is passed on upstream is the plain body.
func readBody(r *http.Request) ([]byte, error) {
	enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))
	r.Header.Del("Content-Encoding")
	var body io.Reader = r.Body
	switch enc {
	case "", "identity":
	case "zstd":
		d, err := zstd.NewReader(r.Body, zstd.WithDecoderMaxMemory(maxBody))
		if err != nil {
			return nil, err
		}
		defer d.Close()
		body = d
	case "gzip", "x-gzip":
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		body = z
	case "deflate":
		z := flate.NewReader(r.Body)
		defer z.Close()
		body = z
	default:
		return nil, fmt.Errorf("unsupported Content-Encoding %q", enc)
	}
	b, err := io.ReadAll(io.LimitReader(body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxBody {
		return nil, fmt.Errorf("request body over %d MB", maxBody>>20)
	}
	r.ContentLength = int64(len(b))
	return b, nil
}
