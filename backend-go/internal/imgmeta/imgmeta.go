// Package imgmeta 图片 AIGC 隐式标识（轮23-4b）：对位 lib/deliverable/image-meta.ts + png-meta.ts + jpeg-meta.ts
// 与 lib/compliance/aigc.ts 的 aigcMetadataJson。PNG 走 iTXt 分块、JPEG 走 XMP APP1 段；
// webp/未知格式原样返回 embedded=false（调用方如实标注）。零外部依赖，字节级可回读校验。
package imgmeta

import (
	"encoding/json"
	"hash/crc32"
	"os"
	"strings"
)

// Producer 服务提供者名（TS producer()：NEXT_PUBLIC_AIGC_PRODUCER → BEACON_AIGC_PRODUCER → 烽火台）。
func Producer() string {
	if v := os.Getenv("NEXT_PUBLIC_AIGC_PRODUCER"); v != "" {
		return v
	}
	if v := os.Getenv("BEACON_AIGC_PRODUCER"); v != "" {
		return v
	}
	return "烽火台"
}

// MetadataJSON 对位 aigcMetadataJson：{"AIGC":{"Label":"1","ContentProducer":...,"ProduceID":...}}。
func MetadataJSON(produceID string) string {
	b, _ := json.Marshal(map[string]any{"AIGC": map[string]string{
		"Label": "1", "ContentProducer": Producer(), "ProduceID": produceID,
	}})
	return string(b)
}

// Sniff 按魔数嗅探 mime（对位 sniffImageMime）。
func Sniff(b []byte) string {
	if len(b) > 8 && b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4e && b[3] == 0x47 {
		return "image/png"
	}
	if len(b) > 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff {
		return "image/jpeg"
	}
	if len(b) > 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return "image/webp"
	}
	return ""
}

// Inject 打标，返回 (新字节, 是否真的写进去了)。
func Inject(bytes []byte, mime, metadataJSON string) ([]byte, bool) {
	switch mime {
	case "image/png":
		out := injectPNG(bytes, metadataJSON)
		return out, out != nil && len(out) != len(bytes)
	case "image/jpeg", "image/jpg":
		out := injectJPEG(bytes, metadataJSON)
		return out, out != nil && len(out) != len(bytes)
	}
	return bytes, false
}

// Read 回读隐式标识；没有则回空。
func Read(bytes []byte, mime string) string {
	switch mime {
	case "image/png":
		return readPNG(bytes)
	case "image/jpeg", "image/jpg":
		return readJPEG(bytes)
	}
	return ""
}

// ── PNG iTXt ──

var pngSig = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

const aigcPNGKeyword = "AIGC"

func isPNG(b []byte) bool {
	if len(b) < 8 {
		return false
	}
	for i, v := range pngSig {
		if b[i] != v {
			return false
		}
	}
	return true
}

func makeChunk(typ string, payload []byte) []byte {
	out := make([]byte, 0, 12+len(payload))
	var lb [4]byte
	n := len(payload)
	lb[0], lb[1], lb[2], lb[3] = byte(n>>24), byte(n>>16), byte(n>>8), byte(n)
	out = append(out, lb[:]...)
	out = append(out, typ...)
	out = append(out, payload...)
	crcInput := append([]byte(typ), payload...)
	c := crc32.ChecksumIEEE(crcInput)
	var cb [4]byte
	cb[0], cb[1], cb[2], cb[3] = byte(c>>24), byte(c>>16), byte(c>>8), byte(c)
	out = append(out, cb[:]...)
	return out
}

func injectPNG(png []byte, metadataJSON string) []byte {
	if !isPNG(png) || len(png) < 16 {
		return png
	}
	ihdrLen := int(png[8])<<24 | int(png[9])<<16 | int(png[10])<<8 | int(png[11])
	ihdrEnd := 8 + 8 + ihdrLen + 4
	if ihdrEnd > len(png) {
		return png
	}
	// iTXt 载荷：关键字\0 压缩标志0 压缩方法0 语言\0 翻译关键字\0 UTF-8 正文
	payload := []byte(aigcPNGKeyword)
	payload = append(payload, 0, 0, 0, 0, 0)
	payload = append(payload, metadataJSON...)
	chunk := makeChunk("iTXt", payload)
	out := make([]byte, 0, len(png)+len(chunk))
	out = append(out, png[:ihdrEnd]...)
	out = append(out, chunk...)
	out = append(out, png[ihdrEnd:]...)
	return out
}

func readPNG(png []byte) string {
	if !isPNG(png) {
		return ""
	}
	p := 8
	for p+8 <= len(png) {
		l := int(png[p])<<24 | int(png[p+1])<<16 | int(png[p+2])<<8 | int(png[p+3])
		if p+8+l > len(png) {
			break
		}
		typ := string(png[p+4 : p+8])
		data := png[p+8 : p+8+l]
		if typ == "iTXt" {
			zero := -1
			for i, v := range data {
				if v == 0 {
					zero = i
					break
				}
			}
			if zero > 0 && string(data[:zero]) == aigcPNGKeyword {
				q := zero + 3
				skipped := 0
				for ; skipped < 2 && q < len(data); q++ {
					if data[q] == 0 {
						skipped++
					}
				}
				return string(data[q:])
			}
		}
		if typ == "IEND" {
			break
		}
		p += 12 + l
	}
	return ""
}

// ── JPEG XMP APP1 ──

const xmpNS = "http://ns.adobe.com/xap/1.0/"
const aigcXMLNS = "https://beacon.aigc/ns/1.0/"

func escapeXML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func unescapeXML(s string) string {
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&amp;", "&")
	return s
}

func xmpPacket(metadataJSON string) string {
	label, producer, produceID := "1", "", ""
	var parsed struct {
		AIGC struct {
			Label           string `json:"Label"`
			ContentProducer string `json:"ContentProducer"`
			ProduceID       string `json:"ProduceID"`
		} `json:"AIGC"`
	}
	if err := json.Unmarshal([]byte(metadataJSON), &parsed); err == nil {
		if parsed.AIGC.Label != "" {
			label = parsed.AIGC.Label
		}
		producer = parsed.AIGC.ContentProducer
		produceID = parsed.AIGC.ProduceID
	}
	return strings.Join([]string{
		`<?xpacket begin="` + "\ufeff" + `" id="W5M0MpCehiHzreSzNTczkc9d"?>`,
		`<x:xmpmeta xmlns:x="adobe:ns:meta/">`,
		`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">`,
		`<rdf:Description rdf:about="" xmlns:aigc="` + aigcXMLNS + `">`,
		`<aigc:Label>` + escapeXML(label) + `</aigc:Label>`,
		`<aigc:ContentProducer>` + escapeXML(producer) + `</aigc:ContentProducer>`,
		`<aigc:ProduceID>` + escapeXML(produceID) + `</aigc:ProduceID>`,
		`<aigc:Metadata>` + escapeXML(metadataJSON) + `</aigc:Metadata>`,
		`</rdf:Description>`,
		`</rdf:RDF>`,
		`</x:xmpmeta>`,
		`<?xpacket end="w"?>`,
	}, "\n")
}

func injectJPEG(jpeg []byte, metadataJSON string) []byte {
	if len(jpeg) <= 4 || jpeg[0] != 0xff || jpeg[1] != 0xd8 {
		return jpeg
	}
	ns := append([]byte(xmpNS), 0)
	body := []byte(xmpPacket(metadataJSON))
	payloadLen := len(ns) + len(body)
	if payloadLen+2 > 0xffff {
		return jpeg
	}
	seg := make([]byte, 0, 4+payloadLen)
	seg = append(seg, 0xff, 0xe1, byte((payloadLen+2)>>8), byte(payloadLen+2))
	seg = append(seg, ns...)
	seg = append(seg, body...)
	at := 2
	if len(jpeg) > 4 && jpeg[2] == 0xff && jpeg[3] == 0xe0 {
		l := int(jpeg[4])<<8 | int(jpeg[5])
		if 2+2+l <= len(jpeg) {
			at = 2 + 2 + l
		}
	}
	out := make([]byte, 0, len(jpeg)+len(seg))
	out = append(out, jpeg[:at]...)
	out = append(out, seg...)
	out = append(out, jpeg[at:]...)
	return out
}

func readJPEG(jpeg []byte) string {
	if len(jpeg) <= 4 || jpeg[0] != 0xff || jpeg[1] != 0xd8 {
		return ""
	}
	ns := xmpNS + "\x00"
	p := 2
	for p+4 <= len(jpeg) {
		if jpeg[p] != 0xff {
			return ""
		}
		marker := jpeg[p+1]
		if marker == 0xd9 || marker == 0xda {
			break
		}
		if marker == 0xff {
			p++
			continue
		}
		l := int(jpeg[p+2])<<8 | int(jpeg[p+3])
		if l < 2 || p+2+l > len(jpeg) {
			return ""
		}
		body := jpeg[p+4 : p+2+l]
		if marker == 0xe1 && len(body) > len(ns) && string(body[:len(ns)]) == ns {
			xmp := string(body[len(ns):])
			start := strings.Index(xmp, "<aigc:Metadata>")
			end := strings.Index(xmp, "</aigc:Metadata>")
			if start >= 0 && end > start {
				return unescapeXML(xmp[start+len("<aigc:Metadata>") : end])
			}
			return ""
		}
		p += 2 + l
	}
	return ""
}
