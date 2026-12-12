package jsx

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

const upperhex = "0123456789ABCDEF"

// EncodeURIComponent = JS 的 encodeURIComponent：保留 A-Z a-z 0-9 - _ . ! ~ * ' ( )，其余按 UTF-8 百分号编码。
func EncodeURIComponent(s string) string {
	return escapeKeep(s, func(c byte) bool {
		return isAlnum(c) || strings.IndexByte("-_.!~*'()", c) >= 0
	}, false)
}

// FormEncode = WHATWG URLSearchParams 的 application/x-www-form-urlencoded 编码：
// 保留 A-Z a-z 0-9 * - . _，空格变 +，其余百分号编码。和 Go 的 url.QueryEscape 在 * 和 ~ 上不同。
func FormEncode(s string) string {
	return escapeKeep(s, func(c byte) bool {
		return isAlnum(c) || strings.IndexByte("*-._", c) >= 0
	}, true)
}

func isAlnum(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

func escapeKeep(s string, keep func(byte) bool, spacePlus bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case keep(c):
			b.WriteByte(c)
		case c == ' ' && spacePlus:
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(upperhex[c>>4])
			b.WriteByte(upperhex[c&15])
		}
	}
	return b.String()
}

// DecodeURIComponent 近似 JS 的 decodeURIComponent（不把 + 当空格）；非法序列返回 false。
// 解出来不是合法 UTF-8（%E4 这种半个字、代理区、超长编码）JS 会抛 URIError，这里也算非法。
func DecodeURIComponent(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return s, true
	}
	v, err := url.PathUnescape(s)
	if err != nil || !utf8.ValidString(v) {
		return s, false
	}
	return v, true
}

// Params 是保序的查询参数，行为对齐 WHATWG URLSearchParams（set 替换第一个同名并删掉其余，append 追加）。
type Params [][2]string

func (p *Params) Set(k, v string) {
	out := (*p)[:0:0]
	done := false
	for _, kv := range *p {
		if kv[0] == k {
			if !done {
				out = append(out, [2]string{k, v})
				done = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !done {
		out = append(out, [2]string{k, v})
	}
	*p = out
}

func (p *Params) Append(k, v string) { *p = append(*p, [2]string{k, v}) }

func (p Params) Get(k string) (string, bool) {
	for _, kv := range p {
		if kv[0] == k {
			return kv[1], true
		}
	}
	return "", false
}

// Encode 按插入顺序序列化（URLSearchParams.toString()）。
func (p Params) Encode() string {
	parts := make([]string, 0, len(p))
	for _, kv := range p {
		parts = append(parts, FormEncode(kv[0])+"="+FormEncode(kv[1]))
	}
	return strings.Join(parts, "&")
}

// ParseForm 按 WHATWG 规则解析 query 串（+ 当空格，非法 % 序列原样保留）。
func ParseForm(q string) Params {
	var p Params
	for _, part := range strings.Split(q, "&") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		p = append(p, [2]string{formDecode(k), formDecode(v)})
	}
	return p
}

func formDecode(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	if !strings.Contains(s, "%") {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && ishex(s[i+1]) && ishex(s[i+2]) {
			b = append(b, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return ValidUTF8(b)
}

func ishex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

// SetSearchParams = const u = new URL(raw); for (k,v) u.searchParams.set(k, v); u.toString()
// 已有的 query 会按 WHATWG 规则重新编码一遍（和浏览器 / Node 一致），fragment 保留。
func SetSearchParams(raw string, kv ...string) (string, error) {
	if _, err := url.Parse(raw); err != nil {
		return "", err
	}
	base, frag, hasFrag := strings.Cut(raw, "#")
	path, query, _ := strings.Cut(base, "?")
	p := ParseForm(query)
	for i := 0; i+1 < len(kv); i += 2 {
		p.Set(kv[i], kv[i+1])
	}
	out := path
	if enc := p.Encode(); enc != "" {
		out += "?" + enc
	}
	if hasFrag {
		out += "#" + frag
	}
	return out, nil
}

// EncodeURL 对齐 Express res.redirect / res.location 用的 encodeurl：已经编码过的 %XX 保留，
// 其余 URL 里不该出现的字符（中文、空格、引号等）按 UTF-8 百分号编码。
func EncodeURL(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) && ishex(s[i+1]) && ishex(s[i+2]) {
			b.WriteString(s[i : i+3])
			i += 2
			continue
		}
		if c == 0x21 || (c >= 0x23 && c <= 0x3B) || c == 0x3D || (c >= 0x3F && c <= 0x5B) || c == 0x5D || c == 0x5F || (c >= 0x61 && c <= 0x7A) || c == 0x7E {
			if c != '%' {
				b.WriteByte(c)
				continue
			}
		}
		b.WriteByte('%')
		b.WriteByte(upperhex[c>>4])
		b.WriteByte(upperhex[c&15])
	}
	return b.String()
}
