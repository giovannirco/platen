// Package packbits implements PackBits run-length coding: TIFF compression
// 32773, PCL raster compression method 2 and PostScript's RunLengthDecode
// filter all use it.
//
// Each run starts with a header byte n: 0..127 copies the next n+1 bytes
// literally, 129..255 repeats the next byte 257-n times. 128 is never written.
package packbits

import "errors"

// ErrTruncated is returned when encoded data ends inside a run.
var ErrTruncated = errors.New("packbits: data ends inside a run")

// Encode appends the PackBits coding of src to dst and returns the result.
func Encode(dst, src []byte) []byte {
	for i := 0; i < len(src); {
		run := 1
		for i+run < len(src) && run < 128 && src[i+run] == src[i] {
			run++
		}
		if run > 1 {
			dst = append(dst, byte(257-run), src[i])
			i += run
			continue
		}
		start := i
		for i < len(src) && i-start < 128 && (i+1 >= len(src) || src[i+1] != src[i]) {
			i++
		}
		dst = append(dst, byte(i-start-1))
		dst = append(dst, src[start:i]...)
	}
	return dst
}

// Decode expands PackBits data. A 128 header byte is skipped.
func Decode(src []byte) ([]byte, error) {
	var out []byte
	for i := 0; i < len(src); {
		n := int(src[i])
		i++
		switch {
		case n < 128:
			if i+n+1 > len(src) {
				return nil, ErrTruncated
			}
			out = append(out, src[i:i+n+1]...)
			i += n + 1
		case n > 128:
			if i >= len(src) {
				return nil, ErrTruncated
			}
			for range 257 - n {
				out = append(out, src[i])
			}
			i++
		}
	}
	return out, nil
}
