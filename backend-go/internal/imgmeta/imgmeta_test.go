package imgmeta

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

// 合成验证（轮23-4b）：真 PNG/JPEG 字节打标后可回读、格式仍可解码；webp/未知格式如实不打。
func TestInjectReadRoundTrip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var pb bytes.Buffer
	if err := png.Encode(&pb, img); err != nil {
		t.Fatal(err)
	}
	meta := MetadataJSON("t1-image-test123")
	tagged, embedded := Inject(pb.Bytes(), "image/png", meta)
	if !embedded || Read(tagged, "image/png") != meta {
		t.Fatalf("PNG 打标回读: embedded=%v read=%q", embedded, Read(tagged, "image/png"))
	}
	if _, err := png.Decode(bytes.NewReader(tagged)); err != nil {
		t.Fatalf("打标后 PNG 应可解码: %v", err)
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, img, nil); err != nil {
		t.Fatal(err)
	}
	taggedJ, embeddedJ := Inject(jb.Bytes(), "image/jpeg", meta)
	if !embeddedJ || Read(taggedJ, "image/jpeg") != meta {
		t.Fatalf("JPEG 打标回读: embedded=%v read=%q", embeddedJ, Read(taggedJ, "image/jpeg"))
	}
	if _, err := jpeg.Decode(bytes.NewReader(taggedJ)); err != nil {
		t.Fatalf("打标后 JPEG 应可解码: %v", err)
	}
	// webp 与未知字节：原样、embedded=false
	webp := []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")
	if out, emb := Inject(webp, "image/webp", meta); emb || len(out) != len(webp) {
		t.Fatal("webp 应如实不打标")
	}
	if got := Sniff(pb.Bytes()); got != "image/png" {
		t.Fatalf("sniff png: %s", got)
	}
	if got := Sniff(jb.Bytes()); got != "image/jpeg" {
		t.Fatalf("sniff jpeg: %s", got)
	}
	if !strings.Contains(meta, `"Label":"1"`) || !strings.Contains(meta, "烽火台") {
		t.Fatalf("元数据 JSON 口径: %s", meta)
	}
}
