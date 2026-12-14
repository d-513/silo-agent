package egress

import (
	"bufio"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

// Answers are decoded only where they are read for a secret's real value (see
// botState.backSwaps), and the origin was asked not to encode those at all.

// zstdWindow is the most an answer may have its reader keep: what a browser
// takes of a site (RFC 9659).
const zstdWindow = 8 << 20

// openers begin reading a body in each encoding the gateway knows.
var openers = map[string]func(r io.Reader) (io.Reader, error){
	"gzip":    func(r io.Reader) (io.Reader, error) { return gzip.NewReader(r) },
	"deflate": openDeflate,
	"br":      func(r io.Reader) (io.Reader, error) { return brotli.NewReader(r), nil },
	"zstd": func(r io.Reader) (io.Reader, error) {
		d, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxWindow(zstdWindow))
		if err != nil {
			return nil, err
		}
		return d, nil
	},
}

func init() { openers["x-gzip"] = openers["gzip"] }

// openDeflate reads what servers call deflate: zlib by the book, the bare
// stream by a good many of them. Browsers take both.
func openDeflate(r io.Reader) (io.Reader, error) {
	br := bufio.NewReader(r)
	head, err := br.Peek(2)
	if err != nil {
		if err == io.EOF && len(head) > 0 {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	if head[0]&0x0f == 8 && (uint16(head[0])<<8|uint16(head[1]))%31 == 0 {
		return zlib.NewReader(br)
	}
	return flate.NewReader(br), nil
}

// unknownEncoding is the first of encs the gateway cannot read, "" when it
// reads them all.
func unknownEncoding(encs []string) string {
	for _, e := range encs {
		if e != "identity" && openers[e] == nil {
			return e
		}
	}
	return ""
}

// decoded reads r through encs, which the origin applied in their order. It is
// r itself when there is nothing to undo.
func decoded(encs []string, r io.Reader) io.Reader {
	for i := len(encs) - 1; i >= 0; i-- {
		if open := openers[encs[i]]; open != nil {
			r = &lateReader{src: r, open: open}
		}
	}
	return r
}

// lateReader opens its decoder with the first Read. A decoder reads its
// format's header as it is made, and an answer's own headers must not wait for
// the first byte of a body that may be long in coming.
type lateReader struct {
	src  io.Reader
	open func(io.Reader) (io.Reader, error)
	r    io.Reader
	err  error
}

func (l *lateReader) Read(p []byte) (int, error) {
	if l.err != nil {
		return 0, l.err
	}
	if l.r == nil {
		// An empty body is empty in every encoding.
		if l.r, l.err = l.open(l.src); l.err != nil {
			return 0, l.err
		}
	}
	return l.r.Read(p)
}
