package pcm

import (
	"fmt"
	"io"
	"strconv"
)

// ICY metadata is transport framing, not compressed audio. Request no metadata
// but strip it if a station still returns an interval. Keep memory bounded.
type icyReader struct {
	r              io.Reader
	interval, left int
}

func icy(r io.Reader, header string) (io.Reader, error) {
	if header == "" {
		return r, nil
	}
	n, err := strconv.Atoi(header)
	if err != nil || n <= 0 || n > 16<<20 {
		return nil, fmt.Errorf("invalid ICY interval")
	}
	return &icyReader{r: r, interval: n, left: n}, nil
}
func (r *icyReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.left == 0 {
		var length [1]byte
		if _, err := io.ReadFull(r.r, length[:]); err != nil {
			return 0, err
		}
		if _, err := io.CopyN(io.Discard, r.r, int64(length[0])*16); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		r.left = r.interval
	}
	n, err := r.r.Read(p[:min(len(p), r.left)])
	r.left -= n
	return n, err
}
