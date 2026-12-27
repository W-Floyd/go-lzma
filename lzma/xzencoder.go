// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lzma

import (
	"io"
	"math"

	"github.com/W-Floyd/go-lzma/internal/liblzma"
)

var (
	// ErrState means that a state is damaged, or is of an encoder with other options or at
	// another position.
	ErrState = liblzma.ErrState
	// ErrHistory means that there is more or less history than the dictionary and the position say.
	ErrHistory = liblzma.ErrHistory
	// ErrPause means that an encoder has no state now, because it is not at a pause.
	ErrPause = liblzma.ErrPause
	// ErrClosed means that the encoder was closed.
	ErrClosed = liblzma.ErrClosed
)

// XZEncoder writes what XZ.CompressRaw makes with an end marker, while it gets the input. It
// holds a dictionary of that, and not all. The sizes of the pieces make no difference.
//
// With XZ.Workers, goroutines run only during calls, so one that is not needed any more can be
// dropped without Close. How many there are makes no difference for the states either.
//
// It can pause, and another encoder can go on from there later, with State and Resume. After
// an error it needs Reset or Resume.
type XZEncoder struct{ s *liblzma.Stream }

func (e XZ) stream(w io.Writer) (*XZEncoder, error) {
	o, err := e.options()
	if err != nil {
		return nil, err
	}
	if o.Memory() > math.MaxInt {
		return nil, ErrOptions
	}
	return &XZEncoder{liblzma.NewStream(w, o)}, nil
}

// NewEncoder is for a new stream.
func (e XZ) NewEncoder(w io.Writer) (*XZEncoder, error) { return e.stream(w) }

// Resume makes an encoder that writes what another one with the same options wrote behind a
// pause at pos. state is what State returned there, and history is the input before pos: all of
// it, or the last e.DictSize bytes. Neither is kept.
func (e XZ) Resume(w io.Writer, pos int64, state, history []byte) (*XZEncoder, error) {
	enc, err := e.stream(w)
	if err != nil {
		return nil, err
	}
	if err := enc.Resume(w, pos, state, history); err != nil {
		return nil, err
	}
	return enc, nil
}

// StateLen is the length of all states, or 0 if the options are not valid.
func (e XZ) StateLen() int {
	o, err := e.options()
	if err != nil {
		return 0
	}
	return o.StateLen()
}

// Memory is about how many bytes an XZEncoder holds, with what Workers need, or 0 if the options are not valid.
func (e XZ) Memory() int64 {
	o, err := e.options()
	if err != nil {
		return 0
	}
	return o.Memory()
}

// Write takes all of p, but it may wait for more before it codes the last few kilobytes, or with
// XZ.Workers the last quarter of a dictionary, and at least 1 MiB.
func (e *XZEncoder) Write(p []byte) (int, error) { return e.s.Write(p) }

// Close codes what is left and the end marker. It does not close the writer.
func (e *XZEncoder) Close() error { return e.s.Close() }

// PauseAt is Write up to the first position from pos on where the encoder can pause, which is
// at. There, everything of the output that is certain has been written. n is how much of p it
// took, which may be from behind at. To go on, Write the rest of p.
//
// If p does not reach far enough, ok is false. The encoder looks some kilobytes ahead, so it
// does not pause in the last ones of the input.
func (e *XZEncoder) PauseAt(pos int64, p []byte) (n int, at int64, ok bool, err error) {
	return e.s.PauseAt(pos, p)
}

// State is all that is needed at a pause to Resume, but for the history. STATE.md has its format.
func (e *XZEncoder) State() ([]byte, error) { return e.s.State() }

// Reset begins a new stream with the same options and without new memory.
func (e *XZEncoder) Reset(w io.Writer) { e.s.Reset(w) }

// Resume is XZ.Resume without new memory. The options must be those of e.
func (e *XZEncoder) Resume(w io.Writer, pos int64, state, history []byte) error {
	return e.s.Resume(w, pos, state, history)
}
