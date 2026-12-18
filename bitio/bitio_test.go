package bitio_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/xypwn/filediver/bitio"
)

type failAfterWriter struct {
	remaining int
}

func (w *failAfterWriter) Write(p []byte) (int, error) {
	if w.remaining <= 0 {
		return 0, errors.New("write limit reached")
	}
	if len(p) > w.remaining {
		n := w.remaining
		w.remaining = 0
		return n, errors.New("write limit reached")
	}
	w.remaining -= len(p)
	return len(p), nil
}

func TestBitio(t *testing.T) {
	b := &bytes.Buffer{}

	// Writing
	w := bitio.NewWriter(b)
	if n, err := w.WriteBits(0b1100, 4); err != nil {
		t.Error(err)
	} else if n != 4 {
		t.Errorf("WriteBits wrote %d bits, expected 4", n)
	}
	if n, err := w.WriteBits(0b111, 3); err != nil {
		t.Error(err)
	} else if n != 3 {
		t.Errorf("WriteBits wrote %d bits, expected 3", n)
	}
	if n, err := w.WriteBits(0b0010001, 7); err != nil {
		t.Error(err)
	} else if n != 7 {
		t.Errorf("WriteBits wrote %d bits, expected 7", n)
	}
	if n, err := w.WriteBitsMany(
		0b1101100111001, 13,
		0b00000, 5,
		0xffffffffffffffff, 64,
	); err != nil {
		t.Error(err)
	} else if n != 82 {
		t.Errorf("WriteBitsMany wrote %d bits, expected 82", n)
	}
	if !w.IsAligned() {
		t.Error("expected w to be byte-aligned")
	}

	// Reading
	r := bitio.NewReader(b)
	if v, _, err := r.ReadBits(8); err != nil {
		t.Error(err)
	} else if v != 0b11111100 {
		t.Errorf("unexpected value: %08b", v)
	}
	if v, _, err := r.ReadBits(7); err != nil {
		t.Error(err)
	} else if v != 0b1001000 {
		t.Errorf("unexpected value: %07b", v)
	}
	if v, _, err := r.ReadBits(9); err != nil {
		t.Error(err)
	} else if v != 0b110011100 {
		t.Errorf("unexpected value: %09b", v)
	}
	if v, _, err := r.ReadBits(8); err != nil {
		t.Error(err)
	} else if v != 0b00000110 {
		t.Errorf("unexpected value: %08b", v)
	}
	if v, _, err := r.ReadBits(64); err != nil {
		t.Error(err)
	} else if v != 0xffffffffffffffff {
		t.Errorf("unexpected value: %016x", v)
	}
	if !r.IsAligned() {
		t.Error("expected r to be byte-aligned")
	}

	// Alignment and flushing
	if _, err := w.WriteBits(0b1111, 4); err != nil {
		t.Error(err)
	}
	if w.IsAligned() {
		t.Error("expected w to not be byte-aligned")
	}
	if err := w.FlushByte(); err != nil {
		t.Error(err)
	}
	if !w.IsAligned() {
		t.Error("expected w to be byte-aligned")
	}
	if v, _, err := r.ReadBits(6); err != nil {
		t.Error(err)
	} else if v != 0b001111 {
		t.Errorf("unexpected value: %06b", v)
	}
	if r.IsAligned() {
		t.Error("expected r to not be byte-aligned")
	}
}

func TestWriteBitsManyPartialError(t *testing.T) {
	w := bitio.NewWriter(&failAfterWriter{remaining: 1})
	n, err := w.WriteBitsMany(0xff, 8, 0xff, 8)
	if err == nil {
		t.Fatal("expected error from underlying writer")
	}
	// First 8 bits flushed cleanly; second call fails on the 8th bit (7 bits written before flush).
	if n != 15 {
		t.Errorf("WriteBitsMany returned %d bits on partial error, expected 15", n)
	}
}
