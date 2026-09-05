package routeros

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"testing"
)

type oneByteReader struct{ r *bytes.Reader }

func (o *oneByteReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return o.r.Read(p[:1])
}

func encodeLength(l uint32) []byte {
	var buf bytes.Buffer
	switch {
	case l < 0x80:
		buf.WriteByte(byte(l))
	case l < 0x4000:
		buf.WriteByte(byte((l >> 8) | 0x80))
		buf.WriteByte(byte(l))
	case l < 0x200000:
		buf.WriteByte(byte((l >> 16) | 0xC0))
		buf.WriteByte(byte(l >> 8))
		buf.WriteByte(byte(l))
	case l < 0x10000000:
		buf.WriteByte(byte((l >> 24) | 0xE0))
		buf.WriteByte(byte(l >> 16))
		buf.WriteByte(byte(l >> 8))
		buf.WriteByte(byte(l))
	default:
		buf.WriteByte(0xF0)
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], l)
		buf.Write(b[:])
	}
	return buf.Bytes()
}

func TestReadLengthFragmented(t *testing.T) {
	tests := []uint32{0x00, 0x7F, 0x80, 0x3FFF, 0x4000, 0x1FFFFF, 0x200000, 0x0FFFFFFF, 0x10000000, 0xFFFFFFFF}
	for _, want := range tests {
		c := &Client{reader: bufio.NewReader(&oneByteReader{r: bytes.NewReader(encodeLength(want))})}
		got, err := c.readLength()
		if err != nil {
			t.Fatalf("len %#x: %v", want, err)
		}
		if got != want {
			t.Fatalf("len prefix %#x: got %#x", want, got)
		}
	}
}

func TestReadWordFragmented(t *testing.T) {
	word := string(bytes.Repeat([]byte("x"), 5000))
	var buf bytes.Buffer
	writeWord(&buf, word)
	c := &Client{reader: bufio.NewReader(&oneByteReader{r: bytes.NewReader(buf.Bytes())})}
	got, err := c.readWord()
	if err != nil {
		t.Fatal(err)
	}
	if got != word {
		t.Fatalf("word mismatch: len %d want %d", len(got), len(word))
	}
}
