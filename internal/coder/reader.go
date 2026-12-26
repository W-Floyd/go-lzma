// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package coder

// piece is how much is decoded at a time.
const piece = 1 << 16

// Reader gives what a decoder decodes, and keeps no more of it than is needed.
type Reader struct {
	D *Decoder
	// Run decodes until D.W has limit bytes. At the end it returns io.EOF.
	Run func(limit int) error

	given int // so much of W was read
	err   error
}

// NewReader is for what d decodes from now on.
func NewReader(d *Decoder, run func(limit int) error) *Reader {
	return &Reader{D: d, Run: run, given: len(d.W)}
}

func (r *Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for r.given == len(r.D.W) {
		if r.err != nil {
			return 0, r.err
		}
		r.trim()
		r.err = r.Run(len(r.D.W) + piece)
	}
	n := copy(p, r.D.W[r.given:])
	r.given += n
	return n, nil
}

// trim drops what no distance can reach, if it is worth it.
func (r *Reader) trim() {
	d := r.D
	keep := int(min(int64(d.Dict), int64(len(d.W))))
	drop := len(d.W) - keep
	if drop < keep || drop < 4*piece {
		return
	}
	copy(d.W, d.W[drop:])
	d.W = d.W[:keep]
	d.Start = max(0, d.Start-drop)
	r.given = keep
}
