package esjson

import (
	"bytes"
	"encoding/json"
	"reflect"
	"io"
	"strings"
	"testing"
)

func stdDecode(t *testing.T, doc string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(doc))
	dec.UseNumber()
	out := map[string]any{}
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("std decode: %v", err)
	}
	return out
}

func TestDecodeMapMatchesStdlib(t *testing.T) {
	docs := []string{
		`{}`,
		`{"a":1,"b":-2.5e-3,"c":1.0E-4,"d":"x","e":true,"f":false,"g":null,"h":[1,"a",null,{"z":[]}]}`,
		`{"s":"quote \" backslash \\ slash \/ nl \n tab \t uni \u00e9 pair \ud83d\ude00 日本語"}`,
		`{ "spaced" : [ 1 , 2 ,3 ] , "obj" : { "k" : "v" } }`,
		`{"dup":1,"dup":2}`,
		`{"es\"cape":"v","\u0061b":1}`,
		`{"hits":{"total":{"value":10000,"relation":"gte"},"hits":[{"_id":"1","_source":{"msg":"hello","timestamp":1700000000123,"x":0.1}}]}}`,
		`{"v":9007199254740993,"w":1.7976931348623157e308}`,
		"{\"nl\":\"a\\nb\"}\n",
	}
	for _, doc := range docs {
		got, err := DecodeMap([]byte(doc))
		if err != nil {
			t.Fatalf("%s: %v", doc, err)
		}
		if want := stdDecode(t, doc); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got  %#v\n want %#v", doc, got, want)
		}
	}
}

func TestDecodeMapRejectsMalformed(t *testing.T) {
	for _, doc := range []string{``, `{`, `{"a"}`, `{"a":}`, `{"a":1,}`, `[1,2]`, `{"a":tru}`, `{"a":"unterminated}`, `{"a":1} x`, `{"a":[1,2}`} {
		if _, err := DecodeMap([]byte(doc)); err == nil {
			t.Errorf("%q: expected error", doc)
		}
	}
}

func TestNestingLimit(t *testing.T) {
	doc := strings.Repeat(`{"a":`, maxDepth+5) + `1` + strings.Repeat(`}`, maxDepth+5)
	if _, err := DecodeMap([]byte(doc)); err == nil {
		t.Fatal("expected nesting error")
	}
}

func TestTypedWalk(t *testing.T) {
	p := New([]byte(`{"skip":{"a":[1,2,{"b":"c"}]},"n":12.50,"s":"v","list":[3,4],"nil":null}`))
	var n json.Number
	var s string
	var list []string
	err := p.Object(func(key []byte) error {
		var err error
		switch string(key) {
		case "n":
			n, err = p.Number()
		case "s":
			s, err = p.String()
		case "list":
			err = p.Array(func() error {
				v, err := p.Number()
				list = append(list, string(v))
				return err
			})
		default:
			err = p.Skip()
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != "12.50" || s != "v" || !reflect.DeepEqual(list, []string{"3", "4"}) {
		t.Fatalf("n=%q s=%q list=%v", n, s, list)
	}
}

func TestReadBodyPool(t *testing.T) {
	var got string
	err := ReadBody(bytes.NewReader([]byte(`{"a":1}`)), func(b []byte) error { got = string(b); return nil })
	if err != nil || got != `{"a":1}` {
		t.Fatalf("got %q err %v", got, err)
	}
}

func FuzzDecodeMap(f *testing.F) {
	f.Add(`{"a":[1,2,{"b":"c\u00e9"}],"d":null}`)
	f.Fuzz(func(t *testing.T, doc string) {
		got, err := DecodeMap([]byte(doc))
		var want map[string]any
		stdErr := json.Unmarshal([]byte(doc), &want)
		if (err == nil) != (stdErr == nil) {
			t.Fatalf("%q: esjson err %v, encoding/json err %v", doc, err, stdErr)
		}
		if err != nil {
			return
		}
		dec := json.NewDecoder(strings.NewReader(doc))
		dec.UseNumber()
		want = map[string]any{}
		if dec.Decode(&want) != nil {
			return
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q mismatch", doc)
		}
	})
}

func TestReadBodyLimitAndErrorBody(t *testing.T) {
	big := io.LimitReader(zeroReader{}, maxBodyBytes+1)
	if err := ReadBody(big, func([]byte) error { return nil }); err == nil {
		t.Fatal("body over the limit must fail")
	}
	if err := ErrorFromBody("400 Bad Request", strings.NewReader(" boom \n")); err == nil || !strings.Contains(err.Error(), "400 Bad Request: boom") {
		t.Fatalf("unexpected error: %v", err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }
