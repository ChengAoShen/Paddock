// Package zdelta compresses what the Hub sends a device, and sends a
// changed answer as its difference from the one the device has.
//
// zstd (fastest level) won over gzip at every size measured: a session
// list of 8 is 3216 bytes raw, 454 with gzip, 409 with zstd; of 200,
// 81146 raw, 4209 gzip, 2407 zstd. With the old answer as zstd's raw
// dictionary, one changed field costs 38 bytes on the list of 8 and 67 on
// the list of 200 (deflate's dictionary is 32 KiB: 3884 there). Under
// about 100 bytes compression adds more than it saves, so small answers go
// as they are (Min).
package zdelta

import (
	"bytes"
	"errors"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// Min is the shortest body worth compressing.
const Min = 128

// Encoders without a dictionary are pooled and used as streams
// (EncodeAll hands work through channels of its own, which a synctest
// bubble may not share). The window is 512 KiB: no
// answer kept or sent whole is longer than that (remote.watchKeepBody).
var (
	plainPool = sync.Pool{New: func() any {
		e, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderConcurrency(1),
			zstd.WithLowerEncoderMem(true), zstd.WithWindowSize(512<<10))
		return e
	}}
)

func encodePlain(body []byte) []byte {
	e := plainPool.Get().(*zstd.Encoder)
	defer plainPool.Put(e)
	var b bytes.Buffer
	e.Reset(&b)
	_, _ = e.Write(body)
	_ = e.Close()
	return b.Bytes()
}

// decodePlain decodes with a decoder of its own: a pooled one would
// share its channels across synctest bubbles; decoding happens only for
// a change.
func decodePlain(z []byte, max int) ([]byte, error) {
	d, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxMemory(uint64(max)+1))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	out, err := d.DecodeAll(z, nil)
	if errors.Is(err, zstd.ErrDecoderSizeExceeded) || err == nil && len(out) > max {
		return nil, ErrTooLong
	}
	return out, err
}

// minDict is the shortest base used as a dictionary.
const minDict = 16

// Encode compresses body; with base (what the other end has, the same
// bytes there), as its difference from base.
func Encode(body, base []byte) []byte {
	if len(base) < minDict {
		return encodePlain(body)
	}
	e, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderConcurrency(1),
		zstd.WithLowerEncoderMem(true), zstd.WithWindowSize(window(len(base)+len(body))), zstd.WithEncoderDictRaw(1, base))
	if err != nil {
		return encodePlain(body)
	}
	defer e.Close()
	return e.EncodeAll(body, nil)
}

// window is the encoder's window for n bytes: no more than they need
// (each dictionary encoder is made for one answer).
func window(n int) int {
	w := zstd.MinWindowSize
	for w < n && w < 8<<20 {
		w <<= 1
	}
	return w
}

// ErrTooLong: the decoded body would pass the limit.
var ErrTooLong = errors.New("zdelta: body too long")

// Decode undoes Encode, with the same base; at most max bytes.
func Decode(z, base []byte, max int) ([]byte, error) {
	if len(base) < minDict {
		return decodePlain(z, max)
	}
	d, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(uint64(max)+uint64(len(base))),
		zstd.WithDecoderDictRaw(1, base))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	out, err := d.DecodeAll(z, nil)
	if err == nil && len(out) > max {
		return nil, ErrTooLong
	}
	return out, err
}
