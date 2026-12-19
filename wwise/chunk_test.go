package wwise

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestOpenBnkRejectsOverflowingChunkSize(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("BKHD")
	binary.Write(&buf, binary.LittleEndian, uint32(8))
	binary.Write(&buf, binary.LittleEndian, uint32(150))
	binary.Write(&buf, binary.LittleEndian, uint32(1))
	buf.WriteString("INIT")
	binary.Write(&buf, binary.LittleEndian, uint32(0xFFFFFFF8))

	if _, err := OpenBnk(bytes.NewReader(buf.Bytes()), nil); err == nil {
		t.Fatal("expected error for overflowing chunk size")
	}
}

func TestOpenBnkRejectsOverflowingHeaderSize(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("BKHD")
	binary.Write(&buf, binary.LittleEndian, uint32(0xFFFFFFF8))
	binary.Write(&buf, binary.LittleEndian, uint32(150))
	binary.Write(&buf, binary.LittleEndian, uint32(1))

	if _, err := OpenBnk(bytes.NewReader(buf.Bytes()), nil); err == nil {
		t.Fatal("expected error for overflowing header size")
	}
}

func TestOpenWemRejectsOverflowingChunkSize(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(12))
	buf.WriteString("WAVE")
	buf.WriteString("JUNK")
	binary.Write(&buf, binary.LittleEndian, uint32(0xFFFFFFF8))

	if _, err := OpenWem(bytes.NewReader(buf.Bytes())); err == nil {
		t.Fatal("expected error for overflowing chunk size")
	}
}
