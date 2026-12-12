// Package jsx 放和 JavaScript 运行时行为逐字对齐的小工具。
//
// 平台从 TypeScript 移植过来，很多对外可见的细节（金额 toFixed、时间 toISOString、字符串按 UTF-16 截断、
// URLSearchParams 的编码、Number() 的宽松解析）客户端和 App 后端已经按 JS 的结果在用，这里照着 ECMAScript 规范实现，
// 不靠 Go 自己的格式化习惯（比如 FormatFloat 的四舍六入五成双和 JS 的 toFixed 就不一样）。
package jsx

import (
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// Number 等价于 JS 的 Number(v)：数字原样、数字字符串解析、空串 0、true 1、null 0、其余 NaN。
func Number(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case int32:
		return float64(x)
	case uint64:
		return float64(x)
	case json.Number:
		return NumberStr(string(x))
	case string:
		return NumberStr(x)
	default:
		return math.NaN()
	}
}

// NumberStr 按 JS StringToNumber 的规则解析：去首尾空白，空串为 0，支持 0x/0o/0b、Infinity，非法为 NaN。
func NumberStr(s string) float64 {
	t := strings.TrimFunc(s, isJSSpace)
	if t == "" {
		return 0
	}
	if len(t) > 2 && t[0] == '0' {
		base := 0
		switch t[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			n, ok := new(big.Int).SetString(t[2:], base)
			if !ok {
				return math.NaN()
			}
			f, _ := new(big.Float).SetInt(n).Float64()
			return f
		}
	}
	switch t {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	// JS 只认十进制字面量：数字、可选小数点、可选指数；不认 "inf"、"nan"、下划线、十六进制浮点
	body := t
	if body[0] == '+' || body[0] == '-' {
		body = body[1:]
	}
	if body == "" || !validDecimal(body) {
		return math.NaN()
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		// 超范围：ParseFloat 返回 ±Inf 和 ErrRange，JS 也是 ±Infinity
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f
		}
		return math.NaN()
	}
	return f
}

func validDecimal(s string) bool {
	i, digits := 0, 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		exp := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			exp++
		}
		if exp == 0 {
			return false
		}
	}
	return i == len(s)
}

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// NumString 等价于 JS 的 String(number)。encoding/json 对 float64 用的就是 ES6 的 Number::toString 算法。
func NumString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	b, _ := json.Marshal(f)
	return string(b)
}

// ToFixed 等价于 JS 的 x.toFixed(digits)：按 x 的精确二进制值取最近的 n，恰好一半时取大的（不是银行家舍入）。
func ToFixed(x float64, digits int) string {
	if math.IsNaN(x) {
		return "NaN"
	}
	if math.Abs(x) >= 1e21 || math.IsInf(x, 0) {
		return NumString(x)
	}
	neg := x < 0
	if neg {
		x = -x
	}
	r := new(big.Rat).SetFloat64(x)
	scale := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil))
	r.Mul(r, scale)
	// n = floor(r + 1/2)
	r.Add(r, big.NewRat(1, 2))
	n := new(big.Int).Quo(r.Num(), r.Denom())
	s := n.String()
	if digits > 0 {
		if len(s) <= digits {
			s = strings.Repeat("0", digits-len(s)+1) + s
		}
		s = s[:len(s)-digits] + "." + s[len(s)-digits:]
	}
	if neg { // 规范：x < 0 就带负号，哪怕舍入后是 0（(-0.004).toFixed(2) === "-0.00"）
		s = "-" + s
	}
	return s
}

// Round 等价于 JS 的 Math.round：就近取整，恰好一半时向 +∞。
func Round(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	f := math.Floor(x)
	if x-f >= 0.5 {
		f++
	}
	return f
}

// ───── 字符串：JS 的 length / slice 按 UTF-16 码元计 ─────

// Len16 = JS 的 s.length。
func Len16(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// Slice16 = JS 的 s.slice(start, end)（end < 0 表示到结尾前 -end 个；大于长度截到长度）。
// 不会从代理对中间切开：切点落在一个 4 字节字符中间时把整个字符让出去，避免产生非法 UTF-8。
func Slice16(s string, start, end int) string {
	total := Len16(s)
	norm := func(i int) int {
		if i < 0 {
			i += total
			if i < 0 {
				i = 0
			}
		}
		if i > total {
			i = total
		}
		return i
	}
	start, end = norm(start), norm(end)
	if start >= end {
		return ""
	}
	var b strings.Builder
	pos := 0
	for _, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if pos >= start && pos+w <= end {
			b.WriteRune(r)
		}
		pos += w
		if pos >= end {
			break
		}
	}
	return b.String()
}

// Head16 = s.slice(0, n)。
func Head16(s string, n int) string {
	if len(s) <= n { // 字节数不超过 n，UTF-16 长度一定也不超过
		return s
	}
	return Slice16(s, 0, n)
}

// Tail16 = s.slice(-n)。
func Tail16(s string, n int) string {
	if n <= 0 {
		return ""
	}
	return Slice16(s, -n, Len16(s))
}

// ValidUTF8 把非法字节换成 U+FFFD（TextDecoder 的行为）。
func ValidUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return strings.ToValidUTF8(string(b), "�")
}

// UTF16Units 给需要逐码元处理的地方（哈希算法和 JS 的 charCodeAt 对齐）。
func UTF16Units(s string) []uint16 { return utf16.Encode([]rune(s)) }

// ───── 时间 ─────

// ISO = JS 的 date.toISOString()：UTC、毫秒三位、Z 结尾。
func ISO(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// NowMs = Date.now()。
func NowMs() int64 { return time.Now().UnixMilli() }

// FromMs = new Date(ms)。
func FromMs(ms int64) time.Time { return time.UnixMilli(ms) }

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ParseDateAny：字符串走 ParseDate，数字当毫秒（new Date(number)）。
func ParseDateAny(v any) (time.Time, bool) {
	switch x := v.(type) {
	case string:
		return ParseDate(x)
	case json.Number:
		f := NumberStr(string(x))
		if math.IsNaN(f) {
			return time.Time{}, false
		}
		return time.UnixMilli(int64(f)), true
	case float64:
		return time.UnixMilli(int64(x)), true
	case int64:
		return time.UnixMilli(x), true
	case int:
		return time.UnixMilli(int64(x)), true
	case time.Time:
		return x, true
	}
	return time.Time{}, false
}

var shanghai = mustLoc("Asia/Shanghai")

func mustLoc(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone(name, 8*3600)
	}
	return l
}

// Shanghai 是北京时间（容器里没有 zoneinfo 时由 time/tzdata 兜底，见 cmd 入口）。
func Shanghai() *time.Location { return shanghai }

// LoadLocation 加载时区，失败退回北京时间（额度周期按它算）。
func LoadLocation(name string) *time.Location {
	if l, err := time.LoadLocation(name); err == nil {
		return l
	}
	return shanghai
}

// ZhDateTime = date.toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai' }) → 2026/1/5 09:02:03
func ZhDateTime(t time.Time) string {
	return t.In(shanghai).Format("2006/1/2 15:04:05")
}

// ZhDate = date.toLocaleDateString('zh-CN', { timeZone: 'Asia/Shanghai' }) → 2026/1/5
func ZhDate(t time.Time) string { return t.In(shanghai).Format("2006/1/2") }

// SvDate = toLocaleDateString('sv-SE', { timeZone }) → 2026-01-05
func SvDate(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = shanghai
	}
	return t.In(loc).Format("2006-01-02")
}

// HourMinute = toLocaleTimeString('en-GB', { timeZone, hour: '2-digit', minute: '2-digit' }) → 09:02
func HourMinute(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = shanghai
	}
	return t.In(loc).Format("15:04")
}
