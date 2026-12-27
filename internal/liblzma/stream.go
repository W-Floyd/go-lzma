// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package liblzma

import (
	"errors"
	"io"
	"math"

	"github.com/W-Floyd/go-lzma/internal/coder"
)

const (
	// ahead is more than the parsers and finders look at from where a packet begins: all
	// cells, and a longest match behind them.
	ahead = cells + coder.MaxMatch

	drain = 1 << 15 // of output that is held back

	// maxHeld is of bytes that a carry may still change, at a pause. Without a limit a
	// damaged state could ask for any amount of output.
	maxHeld = 1 << 16
)

// minSlack is how far data move at least, so that small dictionaries are not slow.
var minSlack = 1 << 16

var (
	ErrClosed  = errors.New("lzma: encoder is closed")
	ErrPause   = errors.New("lzma: encoder is not at a pause")
	ErrHistory = errors.New("lzma: wrong length of history")
)

// Stream is an encoder of LZMA with an end marker that gets its input in pieces.
type Stream struct {
	e   *encoder
	w   io.Writer
	buf []byte // e.data is the start of it

	before int64 // so much of the stream is before buf
	err    error
}

// slack is how much input is coded between two moves.
func (o *Options) slack() int {
	n := max(int(o.Dict)/4, minSlack)
	if o.Workers > 0 {
		// All goroutines wait for each other then.
		n = max(n, 16*blockSize)
	}
	return n
}

func NewStream(w io.Writer, o Options) *Stream {
	buf := make([]byte, int(o.Dict)+o.slack()+ahead)
	s := &Stream{buf: buf}
	s.e = withFinder(newStreamQueue(o), o, nil)
	s.e.Out = make([]byte, 0, drain+1<<10)
	s.begin(w)
	return s
}

func (s *Stream) begin(w io.Writer) {
	s.w, s.err, s.before = w, nil, 0
	e := s.e
	e.base, e.p = 0, 0
	e.begin(s.buf[:0])
	e.final = false
	e.Out = e.Out[:0]
	e.Init()
}

// Reset begins another stream.
func (s *Stream) Reset(w io.Writer) {
	s.e.forget()
	s.begin(w)
	s.e.reset()
}

// Resume begins with the state that another encoder with the same options had at a pause.
func (s *Stream) Resume(w io.Writer, pos int64, state, history []byte) error {
	e := s.e
	e.forget()
	s.begin(w)
	if pos < 0 || int64(len(history)) != min(pos, int64(e.Options.Dict)) {
		s.err = ErrHistory
		return s.err
	}
	if s.err = e.setState(state, pos); s.err != nil {
		return s.err
	}
	s.before = pos - int64(len(history))
	e.base = uint32(s.before)
	e.data = s.buf[:copy(s.buf, history)]
	e.p = len(history)
	return nil
}

// Write codes what it can. The rest waits for more.
func (s *Stream) Write(p []byte) (int, error) {
	n, _, _, err := s.PauseAt(math.MaxInt64, p)
	return n, err
}

// PauseAt is Write up to the first pause from pos on.
func (s *Stream) PauseAt(pos int64, p []byte) (n int, at int64, ok bool, err error) {
	for {
		if s.err != nil {
			return n, 0, false, s.err
		}
		if s.run(pos, false) {
			s.write(0)
			return n, s.before + int64(s.e.p), s.err == nil, s.err
		}
		if n == len(p) || s.err != nil {
			return n, 0, false, s.err
		}
		if len(s.e.data) == len(s.buf) {
			s.slide()
		}
		k := copy(s.buf[len(s.e.data):], p[n:])
		s.e.data = s.buf[:len(s.e.data)+k]
		n += k
	}
}

// Close codes the rest and the end marker.
func (s *Stream) Close() error {
	if s.err != nil {
		if s.err == ErrClosed {
			return nil
		}
		return s.err
	}
	s.run(math.MaxInt64, true)
	s.e.end()
	s.e.Flush()
	s.write(0)
	if s.err != nil {
		return s.err
	}
	s.err = ErrClosed
	return nil
}

// Position is how much of the input was coded.
func (s *Stream) Position() int64 { return s.before + int64(s.e.p) }

func (s *Stream) paused() bool {
	e := s.e
	return e.pos <= e.p && (e.normal == nil || len(e.normal.packets) == 0) && e.Held() <= maxHeld
}

// State is the state at a pause.
func (s *Stream) State() ([]byte, error) {
	switch {
	case s.err != nil:
		return nil, s.err
	case !s.paused():
		return nil, ErrPause
	}
	return s.e.state(s.Position()), nil
}

// run codes what does not depend on input that is not there yet. It ends at a pause from pos
// on, and says so.
func (s *Stream) run(pos int64, finished bool) bool {
	e := s.e
	defer e.pause()
	most := len(e.data) - ahead
	e.final = finished
	if finished {
		most = len(e.data) - 1
	}
	stop := math.MaxInt
	if d := pos - s.before; d < int64(len(s.buf)) {
		stop = int(max(d, 0))
	}
	for {
		if e.p >= stop && s.paused() {
			return true
		}
		if s.err != nil {
			return false
		}
		if e.ahead != nil && !finished && len(e.data) < len(s.buf) && stop > len(e.data) {
			// It is not worth it to start goroutines for little.
			return false
		}
		if queued := e.normal != nil && len(e.normal.packets) > 0; !queued {
			if e.p > most {
				return false
			}
			// After Resume, the finder has not seen the history.
			if e.pos < e.p {
				e.skip(e.p - e.pos)
			}
		}
		if s.before == 0 && e.p == 0 {
			e.first()
		} else {
			e.put(e.packet())
		}
		s.write(drain)
	}
}

// write gives the output away if there is more than so much.
func (s *Stream) write(more int) {
	if s.err != nil || len(s.e.Out) <= more {
		return
	}
	n, err := s.w.Write(s.e.Out)
	if err == nil && n < len(s.e.Out) {
		err = io.ErrShortWrite
	}
	s.e.Out, s.err = s.e.Out[:0], err
}

// slide drops the data that no distance can reach any more. It is for after run, so less than
// ahead is not coded yet.
func (s *Stream) slide() {
	e := s.e
	n := min(e.p, e.searched()) - int(e.Options.Dict)
	e.data = s.buf[:copy(s.buf, e.data[n:])]
	e.p -= n
	e.move(n)
	e.base += uint32(n)
	s.before += int64(n)
}

// Memory is about how much a Stream holds.
func (o *Options) Memory() int64 {
	n := int64(o.Dict) + int64(o.slack()) + ahead + drain
	ring := int64(o.Dict) + 1
	if o.Workers > 0 {
		ring += int64(blockSize)
		n += blocks * int64(blockSize) * (positionSize + usualPairs*8)
	}
	entries := int64(o.mask()) + 1 + ring
	if o.Finder.tree() {
		entries += ring
	}
	if o.Finder.Hashed() > 2 {
		entries += size2
	}
	if o.Finder.Hashed() == 4 {
		entries += size3
	}
	n += 4 * entries
	n += 2 * 0x300 << (o.Props.LC + o.Props.LP)
	if o.Normal {
		n += cells * cellSize
	}
	return n + 1<<16
}
