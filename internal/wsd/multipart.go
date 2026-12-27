package wsd

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// Bounds on the parts of a multipart answer, besides the picture itself.
const (
	maxBoundary    = 256
	maxPartHeaders = 16 << 10
)

var errTooLong = errors.New("the multipart answer is too long")

// parts reads a multipart message one part at a time. It is used instead of
// mime/multipart because a Xerox WorkCentre 3025 puts no line end before a
// boundary.
type parts struct {
	r     *bufio.Reader
	delim []byte
	ended bool
}

func newParts(r io.Reader, boundary string) *parts {
	return &parts{r: bufio.NewReaderSize(r, 32<<10), delim: []byte("--" + boundary)}
}

// Read reads the current part. It returns io.EOF only when the boundary after
// the part was reached, and io.ErrUnexpectedEOF when the message ends before.
func (p *parts) Read(b []byte) (int, error) {
	if p.ended {
		return 0, io.EOF
	}
	if len(b) == 0 {
		return 0, nil
	}
	// What may be the start of a line end and a boundary is held back.
	hold := len(p.delim) + 4
	for {
		data, _ := p.r.Peek(min(p.r.Buffered(), len(b)+hold))
		end, boundary := p.find(data)
		if boundary >= 0 && end == 0 {
			_, _ = p.r.Discard(boundary)
			p.ended = true
			return 0, io.EOF
		}
		if boundary < 0 {
			end = len(data) - hold
		}
		if end > 0 {
			n := copy(b, data[:end])
			_, _ = p.r.Discard(n)
			return n, nil
		}
		if _, err := p.r.Peek(len(data) + 1); err != nil {
			return 0, cutOff(err)
		}
	}
}

// find returns where the part in data ends, without the line end before the
// boundary, and where the boundary starts, which is -1 when there is none.
func (p *parts) find(data []byte) (end, boundary int) {
	for from := 0; ; {
		i := bytes.Index(data[from:], p.delim)
		if i < 0 {
			return 0, -1
		}
		boundary = from + i
		from = boundary + len(p.delim)
		after := data[from:]
		if bytes.HasPrefix(after, []byte("--")) || len(after) > 0 && bytes.IndexByte([]byte("\r\n \t"), after[0]) >= 0 {
			part := bytes.TrimSuffix(data[:boundary], []byte("\n"))
			return len(bytes.TrimSuffix(part, []byte("\r"))), boundary
		}
	}
}

// next goes on to the next part: it skips the rest of the current one, or what
// comes before the first, and the headers. It returns io.EOF after the last.
func (p *parts) next() error {
	if _, err := io.CopyN(io.Discard, p, maxSOAP); err == nil {
		return errTooLong
	} else if err != io.EOF {
		return err
	}
	line, err := p.r.Peek(len(p.delim) + 2)
	if err != nil {
		return cutOff(err)
	}
	if bytes.HasSuffix(line, []byte("--")) {
		return io.EOF
	}
	for size := 0; ; {
		line, err := p.r.ReadSlice('\n')
		if size += len(line); size > maxPartHeaders {
			return errTooLong
		}
		if err != nil {
			return cutOff(err)
		}
		if len(bytes.TrimRight(line, "\r\n")) == 0 {
			p.ended = false
			return nil
		}
	}
}

// cutOff is the error for a message that ends before its last boundary.
func cutOff(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
