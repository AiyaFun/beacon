package jsx

import (
	"math"
	"time"
	"unicode/utf16"
)

// ParseDate = Date.parse(s)（V8 的规则，照 src/date/dateparser-inl.h 逐步翻过来）：
//
//   - ES5 的 ISO 格式：[+-yy]yyyy[-MM[-DD]][THH:mm[:ss[.s…]][Z|±hh:mm|±hhmm]]。月 1~12、日 1~31（2 月 30 号不报错，按天数往后推），
//     24:00 可以；只有日期按 UTC，带时间没时区按本地时间。
//   - 不是 ISO 的交给"旧格式"：Safari 兼容的那一套（月份英文名、am/pm、GMT+8、括号里的注释、12/25 这种）。
//
// 解析不了返回 false（Date.parse 的 NaN）。
func ParseDate(s string) (time.Time, bool) {
	ms, ok := parseDateMs(utf16.Encode([]rune(s)))
	if !ok {
		return time.Time{}, false
	}
	return time.UnixMilli(int64(ms)), true
}

const dpNone = math.MaxInt32

// ── 词法（DateStringTokenizer）──

type dtTag int

const (
	dtInvalid dtTag = iota
	dtEnd
	dtNumber
	dtSymbol
	dtWhite
	dtKeyword
	dtUnknown
)

type kwType int

const (
	kwInvalid kwType = iota
	kwMonth
	kwTimeZone
	kwTimeSep
	kwAmPm
)

type dtoken struct {
	tag    dtTag
	length int
	value  int // 数字的值 / 符号 / 关键字的值
	kw     kwType
}

func (t dtoken) isNumber() bool              { return t.tag == dtNumber }
func (t dtoken) isFixed(n int) bool          { return t.tag == dtNumber && t.length == n }
func (t dtoken) isSymbol(c int) bool         { return t.tag == dtSymbol && t.value == c }
func (t dtoken) isSign() bool                { return t.tag == dtSymbol && (t.value == '+' || t.value == '-') }
func (t dtoken) sign() int                   { return 44 - t.value } // '+' → 1，'-' → -1
func (t dtoken) isKeyword() bool             { return t.tag == dtKeyword }
func (t dtoken) isKeywordType(k kwType) bool { return t.tag == dtKeyword && t.kw == k }
func (t dtoken) isKeywordZ() bool {
	return t.tag == dtKeyword && t.kw == kwTimeZone && t.length == 1 && t.value == 0
}

var keywords = []struct {
	prefix [3]uint16
	typ    kwType
	value  int
}{
	{[3]uint16{'j', 'a', 'n'}, kwMonth, 1}, {[3]uint16{'f', 'e', 'b'}, kwMonth, 2}, {[3]uint16{'m', 'a', 'r'}, kwMonth, 3},
	{[3]uint16{'a', 'p', 'r'}, kwMonth, 4}, {[3]uint16{'m', 'a', 'y'}, kwMonth, 5}, {[3]uint16{'j', 'u', 'n'}, kwMonth, 6},
	{[3]uint16{'j', 'u', 'l'}, kwMonth, 7}, {[3]uint16{'a', 'u', 'g'}, kwMonth, 8}, {[3]uint16{'s', 'e', 'p'}, kwMonth, 9},
	{[3]uint16{'o', 'c', 't'}, kwMonth, 10}, {[3]uint16{'n', 'o', 'v'}, kwMonth, 11}, {[3]uint16{'d', 'e', 'c'}, kwMonth, 12},
	{[3]uint16{'a', 'm', 0}, kwAmPm, 0}, {[3]uint16{'p', 'm', 0}, kwAmPm, 12},
	{[3]uint16{'u', 't', 0}, kwTimeZone, 0}, {[3]uint16{'u', 't', 'c'}, kwTimeZone, 0}, {[3]uint16{'z', 0, 0}, kwTimeZone, 0},
	{[3]uint16{'g', 'm', 't'}, kwTimeZone, 0}, {[3]uint16{'c', 'd', 't'}, kwTimeZone, -5}, {[3]uint16{'c', 's', 't'}, kwTimeZone, -6},
	{[3]uint16{'e', 'd', 't'}, kwTimeZone, -4}, {[3]uint16{'e', 's', 't'}, kwTimeZone, -5}, {[3]uint16{'m', 'd', 't'}, kwTimeZone, -6},
	{[3]uint16{'m', 's', 't'}, kwTimeZone, -7}, {[3]uint16{'p', 'd', 't'}, kwTimeZone, -7}, {[3]uint16{'p', 's', 't'}, kwTimeZone, -8},
	{[3]uint16{'t', 0, 0}, kwTimeSep, 0},
}

// isWhiteOrLT JS 的空白和行终止符（V8 的 IsWhiteSpaceOrLineTerminator）
func isWhiteOrLT(c uint16) bool {
	switch c {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return c >= 0x2000 && c <= 0x200a
}

type tokenizer struct {
	s    []uint16
	pos  int
	next dtoken
}

func (z *tokenizer) ch() uint16 {
	if z.pos < len(z.s) {
		return z.s[z.pos]
	}
	return 0
}

// end V8 的 InputReader 把 NUL 当作结尾（字符串里夹一个 \u0000，后面的都不看了）
func (z *tokenizer) end() bool { return z.ch() == 0 }

func (z *tokenizer) scan() dtoken {
	pre := z.pos
	if z.end() {
		return dtoken{tag: dtEnd}
	}
	c := z.ch()
	switch {
	case c >= '0' && c <= '9':
		n, i := 0, 0
		for z.ch() == '0' { // 前导零先跳过，再数 9 位有效数字
			z.pos++
		}
		for !z.end() && z.ch() >= '0' && z.ch() <= '9' {
			if i < 9 { // kMaxSignificantDigits
				n = n*10 + int(z.ch()-'0')
			}
			i++
			z.pos++
		}
		return dtoken{tag: dtNumber, value: n, length: z.pos - pre}
	case c == ':' || c == '-' || c == '+' || c == '.' || c == ')':
		z.pos++
		return dtoken{tag: dtSymbol, value: int(c), length: 1}
	case c >= 'A' && !isWhiteOrLT(c):
		var pre3 [3]uint16
		n := 0
		for !z.end() && z.ch() >= 'A' && !isWhiteOrLT(z.ch()) {
			if n < 3 {
				pre3[n] = z.ch() | 0x20
			}
			n++
			z.pos++
		}
		for _, k := range keywords {
			if k.prefix == pre3 && (n <= 3 || k.typ == kwMonth) {
				return dtoken{tag: dtKeyword, kw: k.typ, value: k.value, length: n}
			}
		}
		return dtoken{tag: dtKeyword, kw: kwInvalid, length: n}
	case isWhiteOrLT(c):
		z.pos++
		return dtoken{tag: dtWhite, length: 1}
	case c == '(':
		balance := 0
		for {
			switch z.ch() {
			case ')':
				balance--
			case '(':
				balance++
			}
			z.pos++
			if balance <= 0 || z.ch() == 0 {
				break
			}
		}
		return dtoken{tag: dtUnknown}
	}
	z.pos++
	return dtoken{tag: dtUnknown}
}

func (z *tokenizer) Next() dtoken { r := z.next; z.next = z.scan(); return r }
func (z *tokenizer) Peek() dtoken { return z.next }
func (z *tokenizer) skip(c int) bool {
	if z.next.isSymbol(c) {
		z.next = z.scan()
		return true
	}
	return false
}

// ── 三个"作曲家"：日期、时间、时区 ──

type dayComposer struct {
	comp       [3]int
	n          int
	namedMonth int
	iso        bool
}

func isMonth(x int) bool { return x >= 1 && x <= 12 }
func isDay(x int) bool   { return x >= 1 && x <= 31 }

func (d *dayComposer) add(v int) bool {
	if d.n < 3 {
		d.comp[d.n] = v
		d.n++
		return true
	}
	return false
}

func (d *dayComposer) write() (year, month, day int, ok bool) {
	if d.n < 1 {
		return 0, 0, 0, false
	}
	for d.n < 3 { // 月、日缺了就是 1
		d.comp[d.n] = 1
		d.n++
	}
	year, month, day = 0, dpNone, dpNone // 年缺了是 0（→ 2000），KJS 兼容
	if d.namedMonth == dpNone {
		if d.iso || !isDay(d.comp[0]) {
			year, month, day = d.comp[0], d.comp[1], d.comp[2]
		} else {
			month, day, year = d.comp[0], d.comp[1], d.comp[2]
		}
	} else {
		month = d.namedMonth
		if !isDay(d.comp[0]) {
			year, day = d.comp[0], d.comp[1]
		} else {
			day, year = d.comp[0], d.comp[1]
		}
	}
	if !d.iso {
		if year >= 0 && year <= 49 {
			year += 2000
		} else if year >= 50 && year <= 99 {
			year += 1900
		}
	}
	if year > 1<<30-1 || year < -(1<<30) || !isMonth(month) || !isDay(day) {
		return 0, 0, 0, false
	}
	return year, month - 1, day, true
}

type timeComposer struct {
	comp       [4]int
	n          int
	hourOffset int
}

func isMinute(x int) bool      { return x >= 0 && x <= 59 }
func isHour(x int) bool        { return x >= 0 && x <= 23 }
func isMillisecond(x int) bool { return x >= 0 && x <= 999 }

func (t *timeComposer) empty() bool { return t.n == 0 }
func (t *timeComposer) expecting(v int) bool {
	return (t.n == 1 && isMinute(v)) || (t.n == 2 && isMinute(v)) || (t.n == 3 && isMillisecond(v))
}
func (t *timeComposer) add(v int) bool {
	if t.n < 4 {
		t.comp[t.n] = v
		t.n++
		return true
	}
	return false
}
func (t *timeComposer) addFinal(v int) bool {
	if !t.add(v) {
		return false
	}
	for t.n < 4 {
		t.comp[t.n] = 0
		t.n++
	}
	return true
}

func (t *timeComposer) write() (h, m, s, ms int, ok bool) {
	for t.n < 4 {
		t.comp[t.n] = 0
		t.n++
	}
	h, m, s, ms = t.comp[0], t.comp[1], t.comp[2], t.comp[3]
	if t.hourOffset != dpNone {
		if h < 0 || h > 12 {
			return 0, 0, 0, 0, false
		}
		h = h%12 + t.hourOffset
	}
	if !isHour(h) || !isMinute(m) || !isMinute(s) || !isMillisecond(ms) {
		if h != 24 || m != 0 || s != 0 || ms != 0 { // 24 点只能是 24:00:00.000
			return 0, 0, 0, 0, false
		}
	}
	return h, m, s, ms, true
}

type tzComposer struct{ sign, hour, minute int }

func (z *tzComposer) set(offsetHours int) {
	z.sign = 1
	if offsetHours < 0 {
		z.sign = -1
	}
	z.hour, z.minute = offsetHours*z.sign, 0
}
func (z *tzComposer) setSign(s int) {
	z.sign = 1
	if s < 0 {
		z.sign = -1
	}
}
func (z *tzComposer) expecting(v int) bool {
	return z.hour != dpNone && z.minute == dpNone && isMinute(v)
}
func (z *tzComposer) isUTC() bool { return z.hour == 0 && z.minute == 0 }
func (z *tzComposer) empty() bool { return z.hour == dpNone }

// write 秒为单位的偏移；本地时间返回 hasOffset = false
func (z *tzComposer) write() (offset int, hasOffset, ok bool) {
	if z.sign == dpNone {
		return 0, false, true
	}
	if z.hour == dpNone {
		z.hour = 0
	}
	if z.minute == dpNone {
		z.minute = 0
	}
	total := uint32(z.hour)*3600 + uint32(z.minute)*60 // C++ 里是 unsigned 运算（溢出回绕）
	if total > 1<<30-1 {
		return 0, false, false
	}
	o := int(total)
	if z.sign < 0 {
		o = -o
	}
	return o, true, true
}

// readMilliseconds 小数部分取前三位有效数字（位数少的补到百位）
func readMilliseconds(t dtoken) int {
	n, l := t.value, t.length
	switch {
	case l == 1:
		n *= 100
	case l == 2:
		n *= 10
	case l > 3:
		if l > 9 {
			l = 9
		}
		f := 1
		for l > 3 {
			f *= 10
			l--
		}
		n /= f
	}
	return n
}

// parseES5 ISO 格式那一段；解析到哪儿不认识了就把那个词交给旧格式接着来（返回 dtInvalid 表示直接失败）
func parseES5(z *tokenizer, day *dayComposer, tm *timeComposer, tz *tzComposer) dtoken {
	if z.Peek().isSign() {
		signTok := z.Next()
		if !z.Peek().isFixed(6) {
			return signTok
		}
		sign := signTok.sign()
		year := z.Next().value
		if sign < 0 && year == 0 {
			return signTok
		}
		day.add(sign * year)
	} else if z.Peek().isFixed(4) {
		day.add(z.Next().value)
	} else {
		return z.Next()
	}
	if z.skip('-') {
		if !z.Peek().isFixed(2) || !isMonth(z.Peek().value) {
			return z.Next()
		}
		day.add(z.Next().value)
		if z.skip('-') {
			if !z.Peek().isFixed(2) || !isDay(z.Peek().value) {
				return z.Next()
			}
			day.add(z.Next().value)
		}
	}
	if !z.Peek().isKeywordType(kwTimeSep) {
		if z.Peek().tag != dtEnd {
			return z.Next()
		}
	} else {
		z.Next()
		if !z.Peek().isFixed(2) || z.Peek().value < 0 || z.Peek().value > 24 {
			return dtoken{tag: dtInvalid}
		}
		hour24 := z.Peek().value == 24
		tm.add(z.Next().value)
		if !z.skip(':') {
			return dtoken{tag: dtInvalid}
		}
		if !z.Peek().isFixed(2) || !isMinute(z.Peek().value) || (hour24 && z.Peek().value > 0) {
			return dtoken{tag: dtInvalid}
		}
		tm.add(z.Next().value)
		if z.skip(':') {
			if !z.Peek().isFixed(2) || !isMinute(z.Peek().value) || (hour24 && z.Peek().value > 0) {
				return dtoken{tag: dtInvalid}
			}
			tm.add(z.Next().value)
			if z.skip('.') {
				if !z.Peek().isNumber() || (hour24 && z.Peek().value > 0) {
					return dtoken{tag: dtInvalid}
				}
				tm.add(readMilliseconds(z.Next()))
			}
		}
		if z.Peek().isKeywordZ() {
			z.Next()
			tz.set(0)
		} else if z.Peek().isSign() {
			tz.setSign(z.Next().sign())
			if z.Peek().isFixed(4) {
				hm := z.Next().value
				h, m := hm/100, hm%100
				if !isHour(h) || !isMinute(m) {
					return dtoken{tag: dtInvalid}
				}
				tz.hour, tz.minute = h, m
			} else {
				if !z.Peek().isFixed(2) || !isHour(z.Peek().value) {
					return dtoken{tag: dtInvalid}
				}
				tz.hour = z.Next().value
				if !z.skip(':') {
					return dtoken{tag: dtInvalid}
				}
				if !z.Peek().isFixed(2) || !isMinute(z.Peek().value) {
					return dtoken{tag: dtInvalid}
				}
				tz.minute = z.Next().value
			}
		}
		if z.Peek().tag != dtEnd {
			return dtoken{tag: dtInvalid}
		}
	}
	// 只有日期、没时区：按 UTC；带时间没时区：按本地时间
	if tz.empty() && tm.empty() {
		tz.set(0)
	}
	day.iso = true
	return dtoken{tag: dtEnd}
}

func parseDateMs(s []uint16) (float64, bool) {
	z := &tokenizer{s: s}
	z.next = z.scan()
	day := &dayComposer{namedMonth: dpNone}
	tm := &timeComposer{hourOffset: dpNone}
	tz := &tzComposer{sign: dpNone, hour: dpNone, minute: dpNone}

	tok := parseES5(z, day, tm, tz)
	if tok.tag == dtInvalid {
		return 0, false
	}
	hasNumber := day.n > 0
	for ; tok.tag != dtEnd; tok = z.Next() {
		switch {
		case tok.isNumber():
			hasNumber = true
			n := tok.value
			if z.skip(':') {
				if z.skip(':') { // n::
					if !tm.empty() {
						return 0, false
					}
					tm.add(n)
					tm.add(0)
				} else { // n:
					if !tm.add(n) {
						return 0, false
					}
					if z.Peek().isSymbol('.') {
						z.Next()
					}
				}
			} else if z.skip('.') && tm.expecting(n) { // V8 这里先吃掉 '.'，不管后面成不成立
				tm.add(n)
				if !z.Peek().isNumber() {
					return 0, false
				}
				tm.addFinal(readMilliseconds(z.Next()))
			} else if tz.expecting(n) {
				tz.minute = n
			} else if tm.expecting(n) {
				tm.addFinal(n)
				// 时间收尾后面只能是结尾、空白、Z、正负号
				if p := z.Peek(); p.tag != dtEnd && p.tag != dtWhite && !p.isKeywordZ() && !p.isSign() {
					return 0, false
				}
			} else {
				if !day.add(n) {
					return 0, false
				}
				z.skip('-')
			}
		case tok.isKeyword():
			switch {
			case tok.kw == kwAmPm && !tm.empty():
				tm.hourOffset = tok.value
			case tok.kw == kwMonth:
				day.namedMonth = tok.value
				z.skip('-')
			case tok.kw == kwTimeZone && hasNumber:
				tz.set(tok.value)
			default:
				// 读到数字以后不认识的词不行；第一个数字前面的词要用空白之类隔开
				if hasNumber || z.Peek().isNumber() {
					return 0, false
				}
			}
		case tok.isSign() && (tz.isUTC() || !tm.empty()):
			tz.setSign(tok.sign())
			n, length := 0, 0
			if z.Peek().isNumber() {
				t := z.Next()
				n, length = t.value, t.length
			}
			hasNumber = true
			switch {
			case z.Peek().isSymbol(':'):
				tz.hour, tz.minute = n, dpNone
			case length == 1 || length == 2:
				tz.hour, tz.minute = n, 0
			case length == 3 || length == 4:
				tz.hour, tz.minute = n/100, n%100
			default:
				return 0, false
			}
		case (tok.isSign() || tok.isSymbol(')')) && hasNumber:
			return 0, false
		}
	}

	year, month, date, ok1 := day.write()
	h, m, sec, ms, ok2 := tm.write()
	offset, hasOffset, ok3 := tz.write()
	if !ok1 || !ok2 || !ok3 {
		return 0, false
	}
	t := makeDate(makeDay(float64(year), float64(month), float64(date)), float64(h)*3600000+float64(m)*60000+float64(sec)*1000+float64(ms))
	const maxTime = 8.64e15
	if !hasOffset {
		if t < -maxTime-864e6 || t > maxTime+864e6 {
			return 0, false
		}
		t = localToUTC(t)
	} else {
		t -= float64(offset) * 1000
		if t < -maxTime || t > maxTime {
			return 0, false
		}
	}
	if math.IsNaN(t) || math.Abs(t) > maxTime {
		return 0, false
	}
	return math.Trunc(t) + 0, true
}

// makeDay ES 的 MakeDay：月份越界往年上进位，日子越界往后推（2 月 30 号 = 3 月 2 号）
func makeDay(year, month, date float64) float64 {
	if year < -1e6 || year > 1e6 {
		return math.NaN()
	}
	ym := year + math.Floor(month/12)
	mn := int(month - math.Floor(month/12)*12)
	days := daysFromCivil(int64(ym), mn+1, 1)
	return float64(days) + date - 1
}

func makeDate(day, t float64) float64 { return day*86400000 + t }

// daysFromCivil 公历 y-m-d 到 1970-01-01 的天数（Howard Hinnant 的算法，任意年份都对）
func daysFromCivil(y int64, m, d int) int64 {
	if m <= 2 {
		y--
	}
	era := y / 400
	if y < 0 && y%400 != 0 {
		era = (y - 399) / 400
	}
	yoe := y - era*400
	mp := int64((m + 9) % 12)
	doy := (153*mp+2)/5 + int64(d) - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}

// localToUTC 本地时间（毫秒，按"墙上时间"算的）→ UTC 毫秒
func localToUTC(t float64) float64 {
	if time.Local == time.UTC {
		return t
	}
	sec := math.Floor(t / 1000)
	wall := time.Unix(int64(sec), 0).UTC()
	local := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, time.Local)
	return float64(local.Unix())*1000 + (t - sec*1000)
}
