package imgmeta

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func makeMP4Box(boxType string, payloadLen int) []byte {
	total := 8 + payloadLen
	b := make([]byte, total)
	binary.BigEndian.PutUint32(b[0:4], uint32(total))
	copy(b[4:8], boxType)
	return b
}

func TestCheckMP4Faststart(t *testing.T) {
	t.Run("moov before mdat passes", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(makeMP4Box("ftyp", 16))
		buf.Write(makeMP4Box("free", 8))
		buf.Write(makeMP4Box("moov", 32))
		buf.Write(makeMP4Box("mdat", 64))

		res, err := CheckMP4Faststart(&buf, "ep01.mp4")
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if !res.OK || res.FirstBox != "moov" {
			t.Fatalf("want OK/moov, got %+v", res)
		}
	})

	t.Run("mdat before moov fails with ffmpeg fix", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(makeMP4Box("ftyp", 16))
		buf.Write(makeMP4Box("mdat", 64))
		buf.Write(makeMP4Box("moov", 32))

		res, err := CheckMP4Faststart(&buf, "ep02.mp4")
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if res.OK || res.FirstBox != "mdat" {
			t.Fatalf("want !OK/mdat, got %+v", res)
		}
		if !strings.Contains(res.FixCommand, "-movflags +faststart") {
			t.Fatalf("expected ffmpeg faststart hint, got %q", res.FixCommand)
		}
	})

	t.Run("non-mp4 passes safely as unknown", func(t *testing.T) {
		res := CheckMP4FaststartBytes([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, "cover.png")
		if !res.OK || res.FirstBox != "unknown" {
			t.Fatalf("want OK/unknown, got %+v", res)
		}
	})
}
