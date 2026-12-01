package pdf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"testing"
)

// TestHugeImageIsRefusedBeforeDecoding: a tiny PNG that claims enormous
// dimensions is refused from its header.
func TestHugeImageIsRefusedBeforeDecoding(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 100_000)
	binary.BigEndian.PutUint32(ihdr[4:], 100_000)
	ihdr[8], ihdr[9] = 8, 2 // 8-bit RGB
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	if _, err := NewImage(b.Bytes()); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("err %v, want ErrImageTooLarge", err)
	}
}
