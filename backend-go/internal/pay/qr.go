package pay

import (
	"fmt"
	"math"
	"strings"
)

// QR 编码器（字节模式 + 纠错等级 M + 版本 1-10）→ SVG，与 lib/pay/qr.ts 逐函数移植。
// 正确性由 tests/pay/qr.test.ts 同一批 qrcode@1.5.4 黄金向量在 qr_test.go 对拍。

var qrExp [512]int
var qrLog [256]int

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		qrExp[i] = x
		qrLog[x] = i
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		qrExp[i] = qrExp[i-255]
	}
}

func gfMul(a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	return qrExp[qrLog[a]+qrLog[b]]
}

func rsGenerator(degree int) []int {
	poly := []int{1}
	for i := 0; i < degree; i++ {
		next := make([]int, len(poly)+1)
		for j := 0; j < len(poly); j++ {
			next[j] ^= poly[j]
			next[j+1] ^= gfMul(poly[j], qrExp[i])
		}
		poly = next
	}
	return poly
}

func rsEncode(data []int, ecLen int) []int {
	gen := rsGenerator(ecLen)
	res := make([]int, len(data)+ecLen)
	copy(res, data)
	for i := 0; i < len(data); i++ {
		factor := res[i]
		if factor == 0 {
			continue
		}
		for j := 0; j < len(gen); j++ {
			res[i+j] ^= gfMul(gen[j], factor)
		}
	}
	return res[len(data):]
}

// [每块纠错码字, 组1块数, 组1每块数据码字, 组2块数, 组2每块数据码字]
var versionsM = map[int][5]int{
	1: {10, 1, 16, 0, 0}, 2: {16, 1, 28, 0, 0}, 3: {26, 1, 44, 0, 0}, 4: {18, 2, 32, 0, 0},
	5: {24, 2, 43, 0, 0}, 6: {16, 4, 27, 0, 0}, 7: {18, 4, 31, 0, 0}, 8: {22, 2, 38, 2, 39},
	9: {22, 3, 36, 2, 37}, 10: {26, 4, 43, 1, 44},
}

var remainderBits = map[int]int{1: 0, 2: 7, 3: 7, 4: 7, 5: 7, 6: 7, 7: 0, 8: 0, 9: 0, 10: 0}

var alignPos = map[int][]int{
	1: {}, 2: {6, 18}, 3: {6, 22}, 4: {6, 26}, 5: {6, 30},
	6: {6, 34}, 7: {6, 22, 38}, 8: {6, 24, 42}, 9: {6, 26, 46}, 10: {6, 28, 50},
}

func dataCodewordsOf(v int) int {
	t := versionsM[v]
	return t[1]*t[2] + t[3]*t[4]
}

func countBitsOf(v int) int {
	if v <= 9 {
		return 8
	}
	return 16
}

func chooseVersion(byteLen int) (int, error) {
	for v := 1; v <= 10; v++ {
		need := 4 + countBitsOf(v) + byteLen*8
		if need <= dataCodewordsOf(v)*8 {
			return v, nil
		}
	}
	return 0, fmt.Errorf("内容过长（%d 字节），超出版本 10-M 的容量（213 字节）", byteLen)
}

type bitBuffer struct{ bits []int }

func (b *bitBuffer) put(value, length int) {
	for i := length - 1; i >= 0; i-- {
		b.bits = append(b.bits, (value>>uint(i))&1)
	}
}
func (b *bitBuffer) toBytes() []int {
	out := make([]int, (len(b.bits)+7)/8)
	for i, bit := range b.bits {
		if bit != 0 {
			out[i>>3] |= 0x80 >> uint(i&7)
		}
	}
	return out
}

func encodeData(data []byte, version int) []int {
	totalData := dataCodewordsOf(version)
	capacityBits := totalData * 8
	buf := &bitBuffer{}
	buf.put(0b0100, 4)
	buf.put(len(data), countBitsOf(version))
	for _, by := range data {
		buf.put(int(by), 8)
	}
	rem := capacityBits - len(buf.bits)
	if rem > 4 {
		rem = 4
	}
	buf.put(0, rem)
	if len(buf.bits)%8 != 0 {
		buf.put(0, 8-len(buf.bits)%8)
	}
	out := make([]int, totalData)
	copy(out, buf.toBytes())
	start := len(buf.bits) / 8
	for i := start; i < totalData; i++ {
		if (i-start)%2 == 0 {
			out[i] = 0xec
		} else {
			out[i] = 0x11
		}
	}
	return out
}

func buildCodewords(data []int, version int) []int {
	t := versionsM[version]
	ecLen, b1, d1, b2, d2 := t[0], t[1], t[2], t[3], t[4]
	var dataBlocks, ecBlocks [][]int
	offset := 0
	for _, grp := range [][2]int{{b1, d1}, {b2, d2}} {
		for i := 0; i < grp[0]; i++ {
			block := data[offset : offset+grp[1]]
			offset += grp[1]
			dataBlocks = append(dataBlocks, block)
			ecBlocks = append(ecBlocks, rsEncode(block, ecLen))
		}
	}
	out := []int{}
	maxData := 0
	for _, b := range dataBlocks {
		if len(b) > maxData {
			maxData = len(b)
		}
	}
	for i := 0; i < maxData; i++ {
		for _, b := range dataBlocks {
			if i < len(b) {
				out = append(out, b[i])
			}
		}
	}
	for i := 0; i < ecLen; i++ {
		for _, b := range ecBlocks {
			out = append(out, b[i])
		}
	}
	return out
}

func newMatrix(size int) []int {
	m := make([]int, size*size)
	for i := range m {
		m[i] = -1
	}
	return m
}

func placeFunctionPatterns(m []int, size, version int) {
	set := func(r, c, v int) {
		if r >= 0 && r < size && c >= 0 && c < size {
			m[r*size+c] = v
		}
	}
	for _, brbc := range [][2]int{{0, 0}, {0, size - 7}, {size - 7, 0}} {
		br, bc := brbc[0], brbc[1]
		for r := -1; r <= 7; r++ {
			for c := -1; c <= 7; c++ {
				inFinder := r >= 0 && r <= 6 && c >= 0 && c <= 6
				dark := inFinder && (r == 0 || r == 6 || c == 0 || c == 6 || (r >= 2 && r <= 4 && c >= 2 && c <= 4))
				vv := 0
				if dark {
					vv = 1
				}
				set(br+r, bc+c, vv)
			}
		}
	}
	for i := 8; i < size-8; i++ {
		vv := 0
		if i%2 == 0 {
			vv = 1
		}
		m[6*size+i] = vv
		m[i*size+6] = vv
	}
	pos := alignPos[version]
	for _, r := range pos {
		for _, c := range pos {
			if (r == 6 && c == 6) || (r == 6 && c == pos[len(pos)-1]) || (r == pos[len(pos)-1] && c == 6) {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					adr, adc := dr, dc
					if adr < 0 {
						adr = -adr
					}
					if adc < 0 {
						adc = -adc
					}
					mx := adr
					if adc > mx {
						mx = adc
					}
					vv := 0
					if mx != 1 {
						vv = 1
					}
					set(r+dr, c+dc, vv)
				}
			}
		}
	}
	m[(size-8)*size+8] = 1
	for i := 0; i < 9; i++ {
		if i != 6 {
			set(8, i, 0)
		}
		if i != 6 {
			set(i, 8, 0)
		}
	}
	for i := 0; i < 8; i++ {
		set(8, size-1-i, 0)
		if size-1-i != size-8 {
			set(size-1-i, 8, 0)
		}
	}
	if version >= 7 {
		for i := 0; i < 6; i++ {
			for j := 0; j < 3; j++ {
				set(i, size-11+j, 0)
				set(size-11+j, i, 0)
			}
		}
	}
}

func isFunction(r, c, size, version int) bool {
	if r == 6 || c == 6 {
		return true
	}
	if r < 9 && c < 9 {
		return true
	}
	if r < 9 && c >= size-8 {
		return true
	}
	if r >= size-8 && c < 9 {
		return true
	}
	if version >= 7 && ((r < 6 && c >= size-11) || (c < 6 && r >= size-11)) {
		return true
	}
	pos := alignPos[version]
	for _, ar := range pos {
		for _, ac := range pos {
			if (ar == 6 && ac == 6) || (ar == 6 && ac == pos[len(pos)-1]) || (ar == pos[len(pos)-1] && ac == 6) {
				continue
			}
			dr, dc := r-ar, c-ac
			if dr < 0 {
				dr = -dr
			}
			if dc < 0 {
				dc = -dc
			}
			if dr <= 2 && dc <= 2 {
				return true
			}
		}
	}
	return false
}

func placeData(m []int, size, version int, codewords []int, remainder int) {
	totalBits := len(codewords)*8 + remainder
	bitIndex := 0
	nextBit := func() int {
		if bitIndex >= len(codewords)*8 {
			return 0
		}
		return (codewords[bitIndex>>3] >> uint(7-(bitIndex&7))) & 1
	}
	upward := true
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for v := 0; v < size; v++ {
			row := v
			if upward {
				row = size - 1 - v
			}
			for k := 0; k < 2; k++ {
				col := right - k
				if isFunction(row, col, size, version) {
					continue
				}
				if bitIndex >= totalBits {
					continue
				}
				m[row*size+col] = nextBit()
				bitIndex++
			}
		}
		upward = !upward
	}
}

var maskFns = []func(r, c int) bool{
	func(r, c int) bool { return (r+c)%2 == 0 },
	func(r, c int) bool { return r%2 == 0 },
	func(r, c int) bool { return c%3 == 0 },
	func(r, c int) bool { return (r+c)%3 == 0 },
	func(r, c int) bool { return (r/2+c/3)%2 == 0 },
	func(r, c int) bool { return ((r*c)%2)+((r*c)%3) == 0 },
	func(r, c int) bool { return (((r*c)%2)+((r*c)%3))%2 == 0 },
	func(r, c int) bool { return (((r+c)%2)+((r*c)%3))%2 == 0 },
}

func applyMask(m []int, size, version, mask int) []int {
	out := make([]int, len(m))
	copy(out, m)
	fn := maskFns[mask]
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if isFunction(r, c, size, version) {
				continue
			}
			if fn(r, c) {
				out[r*size+c] ^= 1
			}
		}
	}
	return out
}

func formatBits(mask int) int {
	data := (0 << 3) | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem <<= 1
		if rem&0x400 != 0 {
			rem ^= 0x537
		}
	}
	return (((data << 10) | rem) ^ 0x5412) & 0x7fff
}

func versionBits(version int) int {
	rem := version
	for i := 0; i < 12; i++ {
		rem <<= 1
		if rem&0x1000 != 0 {
			rem ^= 0x1f25
		}
	}
	return ((version << 12) | rem) & 0x3ffff
}

func writeFormatAndVersion(m []int, size, version, mask int) {
	bits := formatBits(mask)
	for i := 0; i < 15; i++ {
		bit := (bits >> uint(i)) & 1
		if i < 6 {
			m[i*size+8] = bit
		} else if i == 6 {
			m[7*size+8] = bit
		} else if i == 7 {
			m[8*size+8] = bit
		} else if i == 8 {
			m[8*size+7] = bit
		} else {
			m[8*size+(14-i)] = bit
		}
		if i < 8 {
			m[8*size+(size-1-i)] = bit
		} else {
			m[(size-15+i)*size+8] = bit
		}
	}
	m[(size-8)*size+8] = 1
	if version >= 7 {
		vb := versionBits(version)
		for i := 0; i < 18; i++ {
			bit := (vb >> uint(i)) & 1
			r := i / 3
			c := size - 11 + (i % 3)
			m[r*size+c] = bit
			m[c*size+r] = bit
		}
	}
}

func penalty(m []int, size int) int {
	at := func(r, c int) bool { return m[r*size+c] == 1 }
	score := 0
	for i := 0; i < size; i++ {
		for _, isRow := range []bool{true, false} {
			run := 1
			var prev bool
			if isRow {
				prev = at(i, 0)
			} else {
				prev = at(0, i)
			}
			for j := 1; j < size; j++ {
				var cur bool
				if isRow {
					cur = at(i, j)
				} else {
					cur = at(j, i)
				}
				if cur == prev {
					run++
				} else {
					if run >= 5 {
						score += 3 + (run - 5)
					}
					run = 1
					prev = cur
				}
			}
			if run >= 5 {
				score += 3 + (run - 5)
			}
		}
	}
	for r := 0; r < size-1; r++ {
		for c := 0; c < size-1; c++ {
			v := at(r, c)
			if v == at(r, c+1) && v == at(r+1, c) && v == at(r+1, c+1) {
				score += 3
			}
		}
	}
	p1 := []int{1, 0, 1, 1, 1, 0, 1, 0, 0, 0, 0}
	p2 := []int{0, 0, 0, 0, 1, 0, 1, 1, 1, 0, 1}
	for i := 0; i < size; i++ {
		for j := 0; j <= size-11; j++ {
			for _, isRow := range []bool{true, false} {
				m1, m2 := true, true
				for k := 0; k < 11; k++ {
					var v int
					if isRow {
						if at(i, j+k) {
							v = 1
						}
					} else {
						if at(j+k, i) {
							v = 1
						}
					}
					if v != p1[k] {
						m1 = false
					}
					if v != p2[k] {
						m2 = false
					}
				}
				if m1 {
					score += 40
				}
				if m2 {
					score += 40
				}
			}
		}
	}
	dark := 0
	for i := 0; i < size*size; i++ {
		if m[i] == 1 {
			dark++
		}
	}
	percent := float64(dark*100) / float64(size*size)
	score += int(math.Floor(math.Abs(percent-50)/5)) * 10
	return score
}

// QrDetail 编码结果（矩阵 + 版本 + 掩码）。
type QrDetail struct {
	Matrix  [][]bool
	Version int
	Mask    int
}

func EncodeQrDetail(text string) (QrDetail, error) {
	bytes := []byte(text)
	version, err := chooseVersion(len(bytes))
	if err != nil {
		return QrDetail{}, err
	}
	size := version*4 + 17
	codewords := buildCodewords(encodeData(bytes, version), version)
	base := newMatrix(size)
	placeFunctionPatterns(base, size, version)
	placeData(base, size, version, codewords, remainderBits[version])
	var best []int
	bestMask := 0
	bestScore := int(^uint(0) >> 1)
	for mask := 0; mask < 8; mask++ {
		cand := applyMask(base, size, version, mask)
		writeFormatAndVersion(cand, size, version, mask)
		s := penalty(cand, size)
		if s < bestScore {
			bestScore = s
			best = cand
			bestMask = mask
		}
	}
	matrix := make([][]bool, size)
	for r := 0; r < size; r++ {
		row := make([]bool, size)
		for c := 0; c < size; c++ {
			row[c] = best[r*size+c] == 1
		}
		matrix[r] = row
	}
	return QrDetail{Matrix: matrix, Version: version, Mask: bestMask}, nil
}

// RenderQrSvg 与 TS renderQrSvg 同输出（行内连续深色合并为路径）。
func RenderQrSvg(text string, size int, label string) (string, error) {
	d, err := EncodeQrDetail(text)
	if err != nil {
		return "", err
	}
	matrix := d.Matrix
	n := len(matrix)
	margin := 4
	total := n + margin*2
	px := size
	if px == 0 {
		px = 280
	}
	if label == "" {
		label = "微信支付二维码"
	}
	var path strings.Builder
	for r := 0; r < n; r++ {
		c := 0
		for c < n {
			if !matrix[r][c] {
				c++
				continue
			}
			l := 1
			for c+l < n && matrix[r][c+l] {
				l++
			}
			fmt.Fprintf(&path, "M%d %dh%dv1h-%dz", c+margin, r+margin, l, l)
			c += l
		}
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="%s"><rect width="%d" height="%d" fill="#fff"/><path d="%s" fill="#000"/></svg>`,
		px, px, total, total, label, total, total, path.String()), nil
}
