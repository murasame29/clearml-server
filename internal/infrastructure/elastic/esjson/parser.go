// Package esjson is a small allocation-lean JSON reader for Elasticsearch responses.
// Design and measurements: docs/performance/backend-optimizations.md.
package esjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/clearml/clearml-server/internal/infrastructure/jsonlit"
)

const maxDepth = 512

// Parser walks one JSON document held in memory. It is not safe for concurrent use.
type Parser struct {
	data  []byte
	pos   int
	depth int
}

// New returns a parser over data. The parser never retains data after a value is returned:
// strings and numbers are copied.
func New(data []byte) *Parser { return &Parser{data: data} }

var bufPool = sync.Pool{New: func() any { return bytes.NewBuffer(make([]byte, 0, 64<<10)) }}

// maxPooledBuffer keeps one huge response from pinning memory in the pool.
const maxPooledBuffer = 8 << 20

// ReadBody reads r to the end into a pooled buffer and hands the bytes to fn.
// The slice is only valid during fn.
func ReadBody(r io.Reader, fn func(body []byte) error) error {
	buf := bufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= maxPooledBuffer {
			bufPool.Put(buf)
		}
	}()
	if _, err := buf.ReadFrom(io.LimitReader(r, maxBodyBytes+1)); err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	if buf.Len() > maxBodyBytes {
		return fmt.Errorf("read body: response exceeds %d bytes", maxBodyBytes)
	}
	return fn(buf.Bytes())
}

// maxBodyBytes bounds memory per response. It is far above any page the callers request
// (scroll pages and histogram aggregations are capped by their own size limits), so it only
// trips on a misbehaving or hostile upstream.
const maxBodyBytes = 256 << 20

// maxErrorBody keeps an oversized error page from being copied into the error message.
const maxErrorBody = 64 << 10

// ErrorFromBody builds the error for a non-2xx Elasticsearch response.
func ErrorFromBody(status string, r io.Reader) error {
	raw, _ := io.ReadAll(io.LimitReader(r, maxErrorBody))
	return fmt.Errorf("elasticsearch error %s: %s", status, strings.TrimSpace(string(raw)))
}

func (p *Parser) errorf(format string, args ...any) error {
	return fmt.Errorf("json: offset %d: %s", p.pos, fmt.Sprintf(format, args...))
}

func (p *Parser) skipSpace() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *Parser) peek() (byte, error) {
	p.skipSpace()
	if p.pos >= len(p.data) {
		return 0, io.ErrUnexpectedEOF
	}
	return p.data[p.pos], nil
}

func (p *Parser) expect(c byte) error {
	b, err := p.peek()
	if err != nil {
		return err
	}
	if b != c {
		return p.errorf("expected %q, found %q", c, b)
	}
	p.pos++
	return nil
}

// PeekNull reports whether the next value is the literal null, consuming it if so.
func (p *Parser) PeekNull() (bool, error) {
	b, err := p.peek()
	if err != nil {
		return false, err
	}
	if b != 'n' {
		return false, nil
	}
	return true, p.literal("null")
}

func (p *Parser) literal(word string) error {
	if len(p.data)-p.pos < len(word) || string(p.data[p.pos:p.pos+len(word)]) != word {
		return p.errorf("invalid literal, expected %s", word)
	}
	p.pos += len(word)
	return nil
}

// Object reads an object and calls fn once per member with the raw key bytes.
// fn must consume the member value (with a typed reader or Skip). A null value is an empty object.
// key is only valid until fn returns.
func (p *Parser) Object(fn func(key []byte) error) error {
	null, err := p.PeekNull()
	if err != nil || null {
		return err
	}
	if err := p.expect('{'); err != nil {
		return err
	}
	if p.depth++; p.depth > maxDepth {
		return p.errorf("nesting too deep")
	}
	defer func() { p.depth-- }()
	b, err := p.peek()
	if err != nil {
		return err
	}
	if b == '}' {
		p.pos++
		return nil
	}
	for {
		key, err := p.rawKey()
		if err != nil {
			return err
		}
		if err := p.expect(':'); err != nil {
			return err
		}
		if err := fn(key); err != nil {
			return err
		}
		b, err := p.peek()
		if err != nil {
			return err
		}
		p.pos++
		switch b {
		case ',':
		case '}':
			return nil
		default:
			p.pos--
			return p.errorf("expected ',' or '}', found %q", b)
		}
	}
}

// rawKey returns the key bytes; keys with escapes are decoded into a fresh slice.
func (p *Parser) rawKey() ([]byte, error) {
	b, err := p.peek()
	if err != nil {
		return nil, err
	}
	if b != '"' {
		return nil, p.errorf("expected object key, found %q", b)
	}
	raw, escaped, err := p.scanString()
	if err != nil {
		return nil, err
	}
	if !escaped {
		return raw, nil
	}
	s, err := unquote(raw)
	if err != nil {
		return nil, err
	}
	return []byte(s), nil
}

// Array reads an array and calls fn once per element. fn must consume the element.
// A null value is an empty array.
func (p *Parser) Array(fn func() error) error {
	null, err := p.PeekNull()
	if err != nil || null {
		return err
	}
	if err := p.expect('['); err != nil {
		return err
	}
	if p.depth++; p.depth > maxDepth {
		return p.errorf("nesting too deep")
	}
	defer func() { p.depth-- }()
	b, err := p.peek()
	if err != nil {
		return err
	}
	if b == ']' {
		p.pos++
		return nil
	}
	for {
		if err := fn(); err != nil {
			return err
		}
		b, err := p.peek()
		if err != nil {
			return err
		}
		p.pos++
		switch b {
		case ',':
		case ']':
			return nil
		default:
			p.pos--
			return p.errorf("expected ',' or ']', found %q", b)
		}
	}
}

// scanString consumes a quoted string and returns the bytes between the quotes. slow reports escapes or
// non-ASCII bytes that need encoding/json's decoding (escape handling, invalid UTF-8 replacement).
func (p *Parser) scanString() (raw []byte, slow bool, err error) {
	p.pos++ // opening quote
	start := p.pos
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		switch {
		case c == '"':
			raw = p.data[start:p.pos]
			p.pos++
			if slow && !bytes.ContainsRune(raw, '\\') && utf8.Valid(raw) {
				slow = false
			}
			return raw, slow, nil
		case c == '\\':
			slow = true
			p.pos += 2
		case c < 0x20:
			return nil, false, p.errorf("invalid control character in string")
		default:
			if c >= utf8.RuneSelf {
				slow = true
			}
			p.pos++
		}
	}
	return nil, false, io.ErrUnexpectedEOF
}

func unquote(raw []byte) (string, error) {
	quoted := make([]byte, 0, len(raw)+2)
	quoted = append(quoted, '"')
	quoted = append(quoted, raw...)
	quoted = append(quoted, '"')
	var s string
	if err := json.Unmarshal(quoted, &s); err != nil {
		return "", fmt.Errorf("json: invalid string: %w", err)
	}
	return s, nil
}

// String reads a string value.
func (p *Parser) String() (string, error) {
	b, err := p.peek()
	if err != nil {
		return "", err
	}
	if b != '"' {
		return "", p.errorf("expected string, found %q", b)
	}
	raw, escaped, err := p.scanString()
	if err != nil {
		return "", err
	}
	if escaped {
		return unquote(raw)
	}
	return string(raw), nil
}

// RawNumber returns the bytes of a number literal without copying. The slice is valid until the
// parser's input is released.
func (p *Parser) RawNumber() ([]byte, error) {
	b, err := p.peek()
	if err != nil {
		return nil, err
	}
	start := p.pos
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		if (c < '0' || c > '9') && c != '-' && c != '+' && c != '.' && c != 'e' && c != 'E' {
			break
		}
		p.pos++
	}
	raw := p.data[start:p.pos]
	if !jsonlit.ValidNumber(string(raw)) {
		p.pos = start
		return nil, p.errorf("invalid number starting with %q", b)
	}
	return raw, nil
}

// Number reads a number literal as a json.Number.
func (p *Parser) Number() (json.Number, error) {
	raw, err := p.RawNumber()
	if err != nil {
		return "", err
	}
	return json.Number(raw), nil
}

// Skip consumes one value of any type.
func (p *Parser) Skip() error {
	b, err := p.peek()
	if err != nil {
		return err
	}
	switch b {
	case '{':
		return p.Object(func([]byte) error { return p.Skip() })
	case '[':
		return p.Array(p.Skip)
	case '"':
		_, _, err := p.scanString()
		return err
	case 't':
		return p.literal("true")
	case 'f':
		return p.literal("false")
	case 'n':
		return p.literal("null")
	}
	_, err = p.RawNumber()
	return err
}

// Any reads one value into the generic form encoding/json produces with UseNumber:
// map[string]any, []any, string, json.Number, bool and nil.
func (p *Parser) Any() (any, error) {
	b, err := p.peek()
	if err != nil {
		return nil, err
	}
	switch b {
	case '{':
		m := make(map[string]any, 8)
		err := p.Object(func(key []byte) error {
			v, err := p.Any()
			if err != nil {
				return err
			}
			m[string(key)] = v
			return nil
		})
		return m, err
	case '[':
		s := make([]any, 0, 8)
		err := p.Array(func() error {
			v, err := p.Any()
			if err != nil {
				return err
			}
			s = append(s, v)
			return nil
		})
		return s, err
	case '"':
		return p.String()
	case 't':
		return true, p.literal("true")
	case 'f':
		return false, p.literal("false")
	case 'n':
		return nil, p.literal("null")
	}
	return p.Number()
}

// Done reports an error if anything other than whitespace follows the document.
func (p *Parser) Done() error {
	p.skipSpace()
	if p.pos < len(p.data) {
		return p.errorf("unexpected data after top-level value")
	}
	return nil
}

// ErrEmpty is returned by DecodeMap for an empty body.
var ErrEmpty = errors.New("json: empty body")

// DecodeMap parses a document whose top level is an object (or null) into the generic form.
func DecodeMap(data []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, ErrEmpty
	}
	p := New(data)
	v, err := p.Any()
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, p.Done()
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("json: top-level value is not an object")
	}
	return m, p.Done()
}
