package imgmeta

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"
)

// FaststartResult 描述 MP4 容器的 faststart（moov 在文件头）检测结果。
// 零外部依赖，直接扫描 ISO BMFF 顶层 box 头（不依赖 ffprobe）。
type FaststartResult struct {
	OK         bool   `json:"ok"`
	FirstBox   string `json:"firstBox"` // "moov" | "mdat" | "unknown"
	Reason     string `json:"reason,omitempty"`
	FixCommand string `json:"fixCommand,omitempty"`
}

const mp4HeadLimit = 1 << 16 // 64KB

// CheckMP4FaststartBytes 检查 MP4 头部字节流中 moov 是否位于 mdat 之前。
// 小红书遇到 moov 在尾部的 MP4 会报「无视频流信息」，抖音上传页可能不出表单。
func CheckMP4FaststartBytes(buf []byte, fileName string) FaststartResult {
	if fileName == "" {
		fileName = "video.mp4"
	}
	var off uint64
	n := uint64(len(buf))
	sawFtyp := false

	for off+8 <= n {
		size32 := uint64(binary.BigEndian.Uint32(buf[off : off+4]))
		boxType := string(buf[off+4 : off+8])

		switch boxType {
		case "ftyp":
			sawFtyp = true
		case "moov":
			return FaststartResult{OK: true, FirstBox: "moov"}
		case "mdat":
			outName := strings.TrimSuffix(fileName, ".mp4")
			if outName == fileName {
				outName = strings.TrimSuffix(fileName, ".MP4")
			}
			return FaststartResult{
				OK:         false,
				FirstBox:   "mdat",
				Reason:     fmt.Sprintf("成片 %s 不是 faststart（moov 在文件尾），小红书可能报「无视频流信息」、抖音可能不出表单", fileName),
				FixCommand: fmt.Sprintf(`ffmpeg -i %q -c copy -movflags +faststart %q`, fileName, outName+"-faststart.mp4"),
			}
		}

		boxSize := size32
		if size32 == 1 {
			if off+16 > n {
				break
			}
			boxSize = binary.BigEndian.Uint64(buf[off+8 : off+16])
		} else if size32 == 0 {
			break
		}
		if boxSize < 8 || boxSize > n-off {
			break
		}
		off += boxSize
	}

	reason := "未识别为标准 MP4 容器，跳过 faststart 校验"
	if sawFtyp {
		reason = "前 64KB 内未遇到 moov/mdat（可能元数据较大），已放行"
	}
	return FaststartResult{OK: true, FirstBox: "unknown", Reason: reason}
}

// CheckMP4Faststart 从 io.Reader 读取前 64KB 并检测 faststart。
func CheckMP4Faststart(r io.Reader, fileName string) (FaststartResult, error) {
	buf := make([]byte, mp4HeadLimit)
	n, err := io.ReadFull(r, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return FaststartResult{}, err
	}
	return CheckMP4FaststartBytes(buf[:n], fileName), nil
}
