package httpapi

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func stdJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func checkSame(t *testing.T, v any) {
	t.Helper()
	want, wantErr := stdJSON(v)
	got, gotErr := appendJSON(nil, v)
	if (wantErr != nil) != (gotErr != nil) {
		t.Fatalf("%#v: error mismatch: std %v, fast %v", v, wantErr, gotErr)
	}
	if wantErr == nil && !bytes.Equal(got, want) {
		t.Fatalf("%#v:\n fast %s\n std  %s", v, got, want)
	}
}

type marshalerValue struct{ S string }

type rawMarshaler string

func (m rawMarshaler) MarshalJSON() ([]byte, error) { return []byte(m), nil }

type ptrMarshaler struct{}

func (*ptrMarshaler) MarshalJSON() ([]byte, error) { return []byte(`"p"`), nil }

func (m marshalerValue) MarshalJSON() ([]byte, error) { return []byte(`{ "s" : "` + m.S + `" }`), nil }

func TestAppendJSONMatchesEncodingJSON(t *testing.T) {
	values := []any{
		nil, true, false, "", "plain", `quote " back \ slash / <tag> & amp`,
		"ctl \x00\x01\b\f\n\r\t\x1f\x7f", "utf8 é 日本語 😀", "bad \xff\xfe utf8", "line\u2028sep\u2029", "\u00a0\ufeff",
		0, -1, 1 << 40, int32(-7), int64(math.MaxInt64), int64(math.MinInt64),
		0.0, -0.0, 0.1, 1.5, 1e-6, 9.99e-7, 1e-7, 1.25e-7, 1e20, 1e21, 123456789012345678901234.0, -2.5e-300, math.MaxFloat64, math.SmallestNonzeroFloat64,
		math.NaN(), math.Inf(1), math.Inf(-1),
		json.Number("12"), json.Number("-0.5e+10"), json.Number("1E7"), json.Number(""), json.Number("01"), json.Number("1."), json.Number("abc"), json.Number(" 1"),
		map[string]any(nil), map[string]any{}, []any(nil), []any{}, []string(nil), []string{"a", "b\n"}, []map[string]any(nil), []map[string]any{{"k": 1}, nil},
		map[string]any{"b": 1, "a": []any{"x", nil, 2.5, map[string]any{"z": json.Number("3"), "é": true, "": "empty"}}, "A": time.Date(2026, 1, 2, 3, 4, 5, 6000000, time.UTC)},
		map[string]any{"m": marshalerValue{S: "x"}, "s": struct {
			A int    `json:"a"`
			B string `json:"b,omitempty"`
		}{A: 1}, "f32": float32(0.1), "u": uint8(3), "mm": map[string]string{"y": "1", "x": "2"}},
		map[string]any{"nan": math.NaN()},
		rawMarshaler(` { "a" : [ 1 , "\u00e9<\u2028" , "\/" ] } `), rawMarshaler(`"é\u0000"`), rawMarshaler(`{bad`), rawMarshaler(``),
		rawMarshaler("\"\xff\""), rawMarshaler(`1.50`), map[string]any{"p": (*ptrMarshaler)(nil), "q": &ptrMarshaler{}},
		[]any{1, []any{math.Inf(1)}},
		envelope{Meta: responseMeta{ID: "i", Endpoint: endpointMeta{Name: "n", RequestedVersion: legacyVersion(2.0)}, ErrorData: map[string]any{}}, Data: map[string]any{"k": "v"}},
	}
	for _, v := range values {
		checkSame(t, v)
	}
}

func randomString(r *rand.Rand) string {
	var b strings.Builder
	for range r.IntN(12) {
		switch r.IntN(4) {
		case 0:
			b.WriteByte(byte(r.IntN(0x80)))
		case 1:
			b.WriteByte(byte(r.IntN(0x100)))
		default:
			b.WriteRune(rune(r.IntN(0x3000)))
		}
	}
	return b.String()
}

func randomValue(r *rand.Rand, depth int) any {
	n := 9
	if depth > 3 {
		n = 6
	}
	switch r.IntN(n) {
	case 0:
		return nil
	case 1:
		return r.IntN(2) == 0
	case 2:
		return randomString(r)
	case 3:
		return r.Int64() >> r.IntN(63)
	case 4:
		return math.Float64frombits(r.Uint64())
	case 5:
		return math.Ldexp(r.Float64()-0.5, r.IntN(160)-80)
	case 6:
		m := map[string]any{}
		for range r.IntN(5) {
			m[randomString(r)] = randomValue(r, depth+1)
		}
		return m
	case 7:
		s := make([]any, r.IntN(5))
		for i := range s {
			s[i] = randomValue(r, depth+1)
		}
		return s
	}
	return json.Number([]string{"0", "-1.25", "3e9", "1e-07", "12345678901234567890"}[r.IntN(5)])
}

func TestAppendJSONRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		v := randomValue(r, 0)
		if _, ok := v.(map[string]any); !ok {
			v = map[string]any{"v": v}
		}
		checkSame(t, v)
	}
}

func FuzzAppendString(f *testing.F) {
	f.Add("a\"b\\c\x00\u2028\xff")
	f.Fuzz(func(t *testing.T, s string) { checkSame(t, map[string]any{s: s}) })
}

func FuzzAppendFloat(f *testing.F) {
	f.Add(uint64(0x3ff0000000000000))
	f.Fuzz(func(t *testing.T, bits uint64) { checkSame(t, math.Float64frombits(bits)) })
}

func TestAppendEnvelopeMatchesEncodingJSON(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	envs := []envelope{
		{Meta: responseMeta{ID: "a", Trx: "b", Endpoint: endpointMeta{Name: "tasks.get_all_ex", RequestedVersion: "2.35", ActualVersion: "2.1"},
			ResultCode: 200, ResultMsg: "OK", ErrorData: map[string]any{}}, Data: map[string]any{"tasks": []any{}}},
		{Meta: responseMeta{Endpoint: endpointMeta{RequestedVersion: legacyVersion(1.0), ActualVersion: legacyVersion(1.5)},
			ResultCode: 400, ResultSubcode: 12, ResultMsg: "Bad <\"msg\">", ErrorData: nil}, Data: nil},
		{Meta: responseMeta{ErrorStack: "trace\n", ErrorData: map[string]any{"k": []string{"v"}}}, Data: struct{ X int }{1}},
	}
	for range 200 {
		envs = append(envs, envelope{Meta: responseMeta{ID: randomString(r), ResultMsg: randomString(r), ErrorData: map[string]any{}}, Data: randomValue(r, 0)})
	}
	for _, e := range envs {
		want, wantErr := stdJSON(e)
		got, gotErr := appendEnvelope(nil, &e)
		if (wantErr != nil) != (gotErr != nil) || (wantErr == nil && !bytes.Equal(got, want)) {
			t.Fatalf("envelope mismatch:\n fast %s (%v)\n std  %s (%v)", got, gotErr, want, wantErr)
		}
	}
}

func BenchmarkResponseEncoding(b *testing.B) {
	r := rand.New(rand.NewPCG(5, 6))
	rows := make([]any, 0, 100)
	for range 100 {
		rows = append(rows, map[string]any{"id": randomString(r), "name": "task", "status": "completed", "last_iteration": 1234,
			"last_metrics": map[string]any{"m": map[string]any{"v": map[string]any{"value": 0.125, "min_value": 1e-7, "max_value": 3.5}}},
			"tags":         []any{"a", "b"}, "started": time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	}
	e := envelope{Meta: responseMeta{ID: "x", ErrorData: map[string]any{}}, Data: map[string]any{"tasks": rows}}
	b.Run("encoding/json", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = stdJSON(e)
		}
	})
	b.Run("appendEnvelope", func(b *testing.B) {
		b.ReportAllocs()
		var buf []byte
		for b.Loop() {
			buf, _ = appendEnvelope(buf[:0], &e)
		}
	})
}
