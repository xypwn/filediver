package vorbis

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"

	"github.com/xypwn/filediver/bitio"
)

// buildMinimalSetup builds a minimal valid Wwise-stripped Vorbis setup packet
// (1 channel, 1 codebook, 1 floor, 1 residue, 1 mapping, 1 short-block mode).
func buildMinimalSetup(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	bw := bitio.NewWriter(&buf)
	writeBits := func(val uint64, n uint8) {
		t.Helper()
		if _, err := bw.WriteBits(val, n); err != nil {
			t.Fatalf("WriteBits: %v", err)
		}
	}

	// Codebooks: 1 codebook (ID 0 from aoTuV 603 library)
	writeBits(0, 8) // codebookCountLess1
	writeBits(0, 10)

	// Floors: 1 floor1 with 0 partitions
	writeBits(0, 6) // floorCountLess1
	writeBits(0, 5) // floor1Partitions
	// maximumClass == 0, loop j=0..0:
	writeBits(0, 3) // classDimensionsLess1
	writeBits(0, 2) // classSubclasses
	writeBits(0, 8) // subclassBookPlus1 = 0 (-1, unused)
	writeBits(0, 2) // floor1MultiplierLess1
	writeBits(0, 4) // rangebits

	// Residues: 1 residue (type 0, empty cascade)
	writeBits(0, 6)    // residueCountLess1
	writeBits(0, 2)    // residueType
	writeBits(0, 24)   // residueBegin
	writeBits(128, 24) // residueEnd
	writeBits(15, 24)  // residuePartitionSizeLess1
	writeBits(0, 6)    // residueClassificationsLess1
	writeBits(0, 8)    // residueClassbook
	writeBits(0, 3)    // lowBits
	writeBits(0, 1)    // bitflag

	// Mappings: 1 mapping (1 submap, no coupling)
	writeBits(0, 6) // mappingCountLess1
	writeBits(0, 1) // submapsFlag
	writeBits(0, 1) // squarePolarFlag
	writeBits(0, 2) // mappingReserved
	writeBits(0, 8) // timeConfig
	writeBits(0, 8) // floorNumber
	writeBits(0, 8) // residueNumber

	// Modes: 1 short-block mode
	writeBits(0, 6) // modeCountLess1
	writeBits(0, 1) // blockFlag
	writeBits(0, 8) // mapping

	if err := bw.FlushByte(); err != nil {
		t.Fatalf("FlushByte: %v", err)
	}
	return buf.Bytes()
}

func appendPacket(dst *bytes.Buffer, payload []byte) {
	_ = binary.Write(dst, binary.LittleEndian, uint16(len(payload)))
	dst.Write(payload)
}

func TestDecodeIncludesFinalPacket(t *testing.T) {
	var stream bytes.Buffer
	appendPacket(&stream, buildMinimalSetup(t))
	// Two silent audio packets: packet 0 primes overlap-add (0 samples),
	// packet 1 is the final packet and must produce 128 samples (blocksize/2).
	appendPacket(&stream, []byte{0x00})
	appendPacket(&stream, []byte{0x00})

	cfg := Config{
		Channels:      1,
		SampleRate:    44100,
		Blocksize0Exp: 8,
		Blocksize1Exp: 8,
		Endian:        binary.LittleEndian,
	}
	dec, err := NewDecoder(bytes.NewReader(stream.Bytes()), cfg)
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}

	var totalSamples int
	var packets int
	for {
		samples, err := dec.Decode()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Decode packet %d: %v", packets, err)
		}
		packets++
		totalSamples += len(samples)
	}

	if packets != 2 {
		t.Fatalf("decoded %d packets, want 2", packets)
	}
	if totalSamples != 128 {
		t.Fatalf("decoded %d samples, want 128", totalSamples)
	}
}

func TestReadPacketLastPacketPositionAndTruncation(t *testing.T) {
	d := &Decoder{cfg: Config{Endian: binary.LittleEndian}}

	// Last packet of 4 bytes: after reading, reader must sit at EOF (offset 6),
	// not rewound 3 bytes into the payload.
	var last bytes.Buffer
	appendPacket(&last, []byte{1, 2, 3, 4})
	r := bytes.NewReader(last.Bytes())
	wp, data, err := readPacket(d, r, false)
	if err != nil {
		t.Fatalf("readPacket(last): %v", err)
	}
	if wp.HasNext {
		t.Fatalf("expected HasNext=false for last packet")
	}
	if !bytes.Equal(data[:wp.PacketSize], []byte{1, 2, 3, 4}) {
		t.Fatalf("unexpected payload: %v", data[:wp.PacketSize])
	}
	pos, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		t.Fatalf("Seek: %v", err)
	}
	if pos != int64(last.Len()) {
		t.Fatalf("reader offset = %d, want %d (EOF)", pos, last.Len())
	}

	// Truncated packet: header claims 10 bytes, only 4 available.
	var trunc bytes.Buffer
	_ = binary.Write(&trunc, binary.LittleEndian, uint16(10))
	trunc.Write([]byte{1, 2, 3, 4})
	_, _, err = readPacket(d, bytes.NewReader(trunc.Bytes()), false)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("readPacket(truncated) err = %v, want io.ErrUnexpectedEOF", err)
	}
}
