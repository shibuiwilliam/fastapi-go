package jsonx

import (
	"encoding/json"
	"math/big"
)

func jsonValidStd(data []byte) bool {
	// encoding/json does not know about the BOM that Parse strips.
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}
	return json.Valid(data)
}

// normalize converts a parsed tree into a form reflect.DeepEqual can compare
// (ordered objects become maps; NaN-free floats compare by value).
func normalize(v any) any {
	switch x := v.(type) {
	case *Object:
		m := make(map[string]any, x.Len())
		for k, e := range x.All() {
			m[k] = normalize(e)
		}
		return m
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = normalize(e)
		}
		return m
	case []any:
		r := make([]any, len(x))
		for i, e := range x {
			r[i] = normalize(e)
		}
		return r
	case int64:
		return float64(x) // the encoder may turn 1.0 into 1, so numbers compare by value
	case *big.Int:
		f, _ := new(big.Float).SetInt(x).Float64()
		return f
	case float64:
		if x == 0 {
			return 0.0 // -0 and 0 compare equal
		}
	}
	return v
}
