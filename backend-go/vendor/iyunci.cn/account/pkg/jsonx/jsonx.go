// Package jsonx：保字段顺序的 JSON 对象 + 按 JS 语义取值的小工具。
//
// 为什么不用 map[string]any：数据库行、渠道回包、AI 厂商的响应要原样转给客户端，
// Go 的 map 序列化会把键按字母排序、把数字转成 float64（1.50 变 1.5、超过 2^53 的整数丢精度）。
// 这里对象保留原来的键顺序，数字保留原文（json.Number），序列化不转义 < > &，和 JSON.stringify 一致。
package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strings"

	"iyunci.cn/account/pkg/jsx"
)

type undefinedT struct{}

// Undefined 表示 JS 的 undefined：放进 Object 等于没有这个键（JSON.stringify 会跳过）。
var Undefined = undefinedT{}

// Object 是保序的 JSON 对象。零值可用。
type Object struct {
	keys []string
	vals map[string]any
}

func NewObject() *Object { return &Object{vals: map[string]any{}} }

// O 用成对的 键, 值 建对象（值是 Undefined 的跳过）：O("code", 200, "message", "OK")
func O(kv ...any) *Object {
	o := NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func (o *Object) init() {
	if o.vals == nil {
		o.vals = map[string]any{}
	}
}

// Set 已有的键原位替换（和 JS 给已有属性赋值一样不改顺序），新键追加；值为 Undefined 等于删除。
func (o *Object) Set(k string, v any) *Object {
	o.init()
	if _, ok := v.(undefinedT); ok {
		o.Delete(k)
		return o
	}
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
	return o
}

func (o *Object) Delete(k string) {
	if o == nil || o.vals == nil {
		return
	}
	if _, ok := o.vals[k]; !ok {
		return
	}
	delete(o.vals, k)
	for i, x := range o.keys {
		if x == k {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
}

func (o *Object) Get(k string) (any, bool) {
	if o == nil || o.vals == nil {
		return nil, false
	}
	v, ok := o.vals[k]
	return v, ok
}

// V 取值，没有返回 nil（相当于 JS 的 o.k ?? null，不区分 undefined 和 null 的场合用）。
func (o *Object) V(k string) any {
	v, _ := o.Get(k)
	return v
}

func (o *Object) Has(k string) bool {
	_, ok := o.Get(k)
	return ok
}

func (o *Object) Keys() []string {
	if o == nil {
		return nil
	}
	return append([]string(nil), o.keys...)
}

func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// Clone 浅拷贝（{ ...o }）。
func (o *Object) Clone() *Object {
	c := NewObject()
	if o == nil {
		return c
	}
	for _, k := range o.keys {
		c.Set(k, o.vals[k])
	}
	return c
}

// Merge 等价 { ...o, ...p }：p 的键覆盖 o 的（原位），p 独有的追加。
func (o *Object) Merge(p *Object) *Object {
	c := o.Clone()
	if p == nil {
		return c
	}
	for _, k := range p.keys {
		c.Set(k, p.vals[k])
	}
	return c
}

// Str 取字符串字段（不是字符串返回 ""、false）。
func (o *Object) Str(k string) (string, bool) {
	s, ok := o.V(k).(string)
	return s, ok
}

// S 取字符串字段，不是字符串就是 ""。
func (o *Object) S(k string) string {
	s, _ := o.Str(k)
	return s
}

// Obj 取子对象（不是对象返回 nil）。
func (o *Object) Obj(k string) *Object {
	c, _ := o.V(k).(*Object)
	return c
}

// Arr 取数组（不是数组返回 nil）。
func (o *Object) Arr(k string) []any {
	a, _ := o.V(k).([]any)
	return a
}

// Num 取数字（JSON number；不是数字返回 NaN、false）。
func (o *Object) Num(k string) (float64, bool) {
	return AsNumber(o.V(k))
}

// MarshalJSON 按插入顺序输出，跳过 Undefined。
func (o *Object) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("null"), nil
	}
	var b bytes.Buffer
	b.WriteByte('{')
	first := true
	for _, k := range o.keys {
		v := o.vals[k]
		if _, ok := v.(undefinedT); ok {
			continue
		}
		if !first {
			b.WriteByte(',')
		}
		first = false
		kb, _ := Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		vb, err := Marshal(v)
		if err != nil {
			return nil, err
		}
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// UnmarshalJSON 解析 JSON 对象（数字保留原文）。
func (o *Object) UnmarshalJSON(data []byte) error {
	v, err := Parse(data)
	if err != nil {
		return err
	}
	obj, ok := v.(*Object)
	if !ok {
		return fmt.Errorf("jsonx: 不是 JSON 对象")
	}
	*o = *obj
	return nil
}

// Marshal = JSON.stringify：不转义 < > &，结尾不带换行。NaN / Inf 输出 null（JS 也是）。
func Marshal(v any) ([]byte, error) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return []byte("null"), nil
		}
	case undefinedT:
		return []byte("null"), nil
	case []any:
		// 逐个元素走 Marshal：里面的 NaN / Undefined 也按 JS 输出 null
		if x == nil {
			return []byte("null"), nil
		}
		var b bytes.Buffer
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			eb, err := Marshal(e)
			if err != nil {
				return nil, err
			}
			b.Write(eb)
		}
		b.WriteByte(']')
		return b.Bytes(), nil
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return jsFix(bytes.TrimRight(b.Bytes(), "\n")), nil
}

// jsFix 把 encoding/json 和 JSON.stringify 不一样的几处改成 JS 的写法：
// 字符串里 \u0008 → \b、\u000c → \f，U+2028 / U+2029 不转义；数字 -0 → 0。
func jsFix(b []byte) []byte {
	if !bytes.Contains(b, []byte(`\u`)) && !bytes.Contains(b, []byte("-0")) {
		return b
	}
	out := make([]byte, 0, len(b))
	inStr := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inStr {
			if c == '\\' && i+1 < len(b) {
				if b[i+1] == 'u' && i+5 < len(b) {
					switch string(b[i+2 : i+6]) {
					case "0008":
						out = append(out, '\\', 'b')
						i += 5
						continue
					case "000c":
						out = append(out, '\\', 'f')
						i += 5
						continue
					case "2028":
						out = append(out, "\u2028"...)
						i += 5
						continue
					case "2029":
						out = append(out, "\u2029"...)
						i += 5
						continue
					}
				}
				out = append(out, c, b[i+1])
				i++
				continue
			}
			if c == '"' {
				inStr = false
			}
			out = append(out, c)
			continue
		}
		if c == '"' {
			inStr = true
		} else if c == '-' && i+1 < len(b) && b[i+1] == '0' && (i+2 == len(b) || !isNumByte(b[i+2])) {
			continue // -0 → 0
		}
		out = append(out, c)
	}
	return out
}

func isNumByte(c byte) bool { return c >= '0' && c <= '9' || c == '.' || c == 'e' || c == 'E' }

// MustString 序列化成字符串（出错说明值里有不能序列化的东西，是代码问题）。
func MustString(v any) string {
	b, err := Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// Parse 解析任意 JSON：对象 → *Object，数组 → []any，数字 → json.Number，其余照常。要求只有一个值。
func Parse(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("jsonx: JSON 后面还有多余内容")
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := NewObject()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, errors.New("jsonx: 对象键不是字符串")
				}
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v) // 重复键：后面的覆盖前面的，位置按第一次出现（和 JSON.parse 一致）
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("jsonx: 意外的 %v", t)
	default:
		return tok, nil // string / json.Number / bool / nil
	}
}

// ParseObject 解析并要求是对象。
func ParseObject(data []byte) (*Object, error) {
	v, err := Parse(data)
	if err != nil {
		return nil, err
	}
	o, ok := v.(*Object)
	if !ok {
		return nil, errors.New("jsonx: 不是 JSON 对象")
	}
	return o, nil
}

// Decode 把任意值（通常是 *Object）转成结构体：先序列化再按 encoding/json 解。
func Decode(v any, out any) error {
	b, err := Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// FromValue 把 Go 值（结构体、map）转成 jsonx 的通用表示（*Object / []any / json.Number …）。
func FromValue(v any) any {
	switch v.(type) {
	case nil, string, bool, json.Number, *Object:
		return v
	}
	b, err := Marshal(v)
	if err != nil {
		return nil
	}
	out, err := Parse(b)
	if err != nil {
		return nil
	}
	return out
}

// ───── 按 JS 语义取值 ─────

// AsNumber：是数字（json.Number 或 Go 数值）就返回它的值。
func AsNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		return jsx.NumberStr(string(x)), true
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	case float32:
		return float64(x), true
	}
	return math.NaN(), false
}

// Truthy = JS 的布尔转换。
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil, undefinedT:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number, float64, int, int64, int32, float32:
		f, _ := AsNumber(x)
		return f != 0 && !math.IsNaN(f)
	}
	return true
}

// String = JS 的 String(v)（对象 / 数组只处理常见情况）。
func String(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case undefinedT:
		return "undefined"
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return jsx.NumString(jsx.NumberStr(string(x)))
	case float64:
		return jsx.NumString(x)
	case int:
		return jsx.NumString(float64(x))
	case int64:
		return jsx.NumString(float64(x))
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			if e == nil {
				continue
			}
			parts[i] = String(e)
		}
		return strings.Join(parts, ",")
	case *Object:
		return "[object Object]"
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Slice {
		parts := make([]string, rv.Len())
		for i := range parts {
			parts[i] = String(rv.Index(i).Interface())
		}
		return strings.Join(parts, ",")
	}
	return fmt.Sprint(v)
}

// Or = JS 的 a || b：a 为真值就用 a，否则 b。
func Or(vals ...any) any {
	for _, v := range vals {
		if Truthy(v) {
			return v
		}
	}
	if len(vals) == 0 {
		return nil
	}
	return vals[len(vals)-1]
}

// Coalesce = a ?? b：第一个不是 nil / Undefined 的。
func Coalesce(vals ...any) any {
	for _, v := range vals {
		if v == nil {
			continue
		}
		if _, ok := v.(undefinedT); ok {
			continue
		}
		return v
	}
	return nil
}

// Path 按键 / 下标一路往下取（a?.b?.[0]?.c），中途不是对象 / 数组就返回 nil。
func Path(v any, path ...any) any {
	cur := v
	for _, p := range path {
		switch k := p.(type) {
		case string:
			o, ok := cur.(*Object)
			if !ok {
				return nil
			}
			cur = o.V(k)
		case int:
			a, ok := cur.([]any)
			if !ok || k < 0 || k >= len(a) {
				return nil
			}
			cur = a[k]
		default:
			return nil
		}
	}
	return cur
}

// TypeOf：JS 的 typeof 加上 null / array 区分（zod 的 parsedType 用这套名字）。
func TypeOf(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case undefinedT:
		return "undefined"
	case string:
		return "string"
	case bool:
		return "boolean"
	case json.Number, float64, int, int64:
		f, _ := AsNumber(x)
		if math.IsNaN(f) {
			return "nan"
		}
		return "number"
	case []any:
		return "array"
	case *Object:
		return "object"
	}
	return "object"
}

// Num 生成一个 JS 数字值：有限数是 json.Number（输出时按 JS 的数字格式）；
// NaN / ±Infinity 原样是 float64（json.Number 装不下它们，Marshal 输出 null，和 JSON.stringify 一样）。
func Num(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return f
	}
	return json.Number(jsx.NumString(f))
}

// JSNormalize 按 JS 里「JSON.parse 出来的值」的样子规整一份（原值不动）：
//   - 数字按 JS 的写法（"0.310" → 0.31，超出双精度的整数照 JS 丢精度）
//   - 对象里像数组下标的键（"0"、"12"）排在最前面、按大小排，其余键保持原顺序（JS 对象的属性顺序）
//
// 要把请求里的值原样再 JSON.stringify 出去（存库、回给客户端、拼进提示词）时用，结果才和原 JS 版一字不差。
func JSNormalize(v any) any {
	switch x := v.(type) {
	case json.Number:
		return Num(jsx.NumberStr(string(x)))
	case float64:
		return Num(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = JSNormalize(e)
		}
		return out
	case *Object:
		if x == nil {
			return x
		}
		var idx []string
		var rest []string
		for _, k := range x.keys {
			if _, ok := arrayIndex(k); ok {
				idx = append(idx, k)
			} else {
				rest = append(rest, k)
			}
		}
		sort.SliceStable(idx, func(i, j int) bool { a, _ := arrayIndex(idx[i]); b, _ := arrayIndex(idx[j]); return a < b })
		o := NewObject()
		for _, k := range append(idx, rest...) {
			o.Set(k, JSNormalize(x.vals[k]))
		}
		return o
	}
	return v
}

// arrayIndex JS 的数组下标：规范的十进制写法（没有前导 0），小于 2^32-1。
func arrayIndex(k string) (uint32, bool) {
	if k == "" || len(k) > 10 || (len(k) > 1 && k[0] == '0') {
		return 0, false
	}
	var n uint64
	for i := 0; i < len(k); i++ {
		c := k[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	if n >= 1<<32-1 {
		return 0, false
	}
	return uint32(n), true
}
