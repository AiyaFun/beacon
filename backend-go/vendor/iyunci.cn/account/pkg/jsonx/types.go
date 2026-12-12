package jsonx

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"

	"iyunci.cn/account/pkg/jsx"
)

// Int 解码时数字、数字字符串都认（火山的 SQL 端点把 bigint 以字符串返回，pglite 返回数字），null 为 0。
// 等价于 TS 里到处写的 Number(row.x)。
type Int int64

func (n *Int) UnmarshalJSON(b []byte) error {
	f, err := flexNumber(b)
	if err != nil {
		return err
	}
	if math.IsNaN(f) {
		*n = 0
		return nil
	}
	*n = Int(int64(f))
	return nil
}

func (n Int) MarshalJSON() ([]byte, error) { return []byte(strconv.FormatInt(int64(n), 10)), nil }

// Float 同 Int，带小数。
type Float float64

func (n *Float) UnmarshalJSON(b []byte) error {
	f, err := flexNumber(b)
	if err != nil {
		return err
	}
	*n = Float(f)
	return nil
}

func (n Float) MarshalJSON() ([]byte, error) { return Marshal(float64(n)) }

func flexNumber(b []byte) (float64, error) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return 0, nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return 0, err
		}
		return jsx.NumberStr(s), nil
	}
	if string(b) == "true" {
		return 1, nil
	}
	if string(b) == "false" {
		return 0, nil
	}
	return jsx.NumberStr(string(b)), nil
}

// NullInt：可空的整数（null → Valid=false）。
type NullInt struct {
	V     int64
	Valid bool
}

func (n *NullInt) UnmarshalJSON(b []byte) error {
	if string(bytes.TrimSpace(b)) == "null" {
		*n = NullInt{}
		return nil
	}
	f, err := flexNumber(b)
	if err != nil {
		return err
	}
	*n = NullInt{V: int64(f), Valid: !math.IsNaN(f)}
	return nil
}

func (n NullInt) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return []byte(strconv.FormatInt(n.V, 10)), nil
}

// Ptr 取 NullInt 的值指针（nil = null）。
func (n NullInt) Ptr() *int64 {
	if !n.Valid {
		return nil
	}
	v := n.V
	return &v
}
