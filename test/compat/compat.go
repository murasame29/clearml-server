// Package compat is a differential harness comparing a Python reference
// server with a Go candidate server over identical HTTP requests.
package compat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Case is one request replayed against both servers.
type Case struct {
	Name    string
	Method  string
	Path    string
	Headers map[string]string
	Cookies map[string]string
	Body    any    // JSON-encoded when RawBody is empty
	RawBody string // sent verbatim when set
	// IgnorePaths lists dotted JSON paths excluded from comparison ("meta.trx").
	IgnorePaths []string
	// After runs sequentially once this case was sent, to check side effects.
	After []Case
	// CompareHeaders lists response headers compared in addition to Content-Type.
	CompareHeaders []string
}

// Target is one server under test.
type Target struct {
	Name    string
	BaseURL string
}

// Response is a captured, parsed response.
type Response struct {
	Status  int
	Headers http.Header
	Raw     []byte
	Body    any // decoded JSON, []any for JSON lines, or string for non-JSON
}

// Mismatch is one difference between reference and candidate.
type Mismatch struct {
	Case string
	Path string
	Ref  string
	Cand string
}

func (m Mismatch) String() string {
	return fmt.Sprintf("[%s] %s: reference=%s candidate=%s", m.Case, m.Path, m.Ref, m.Cand)
}

// Runner executes cases against both targets.
type Runner struct {
	Ref, Cand Target
	Client    *http.Client
}

// NewRunner builds a Runner with a client that does not follow redirects.
func NewRunner(ref, cand Target) *Runner {
	return &Runner{Ref: ref, Cand: cand, Client: &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Run executes the case and its After steps and returns all mismatches.
func (r *Runner) Run(ctx context.Context, c Case) ([]Mismatch, error) {
	var out []Mismatch
	for _, step := range append([]Case{c}, c.After...) {
		a, err := r.Do(ctx, r.Ref, step)
		if err != nil {
			return out, fmt.Errorf("reference %s: %w", step.Name, err)
		}
		b, err := r.Do(ctx, r.Cand, step)
		if err != nil {
			return out, fmt.Errorf("candidate %s: %w", step.Name, err)
		}
		out = append(out, Compare(step, a, b)...)
	}
	return out, nil
}

// Do sends the case to one target.
func (r *Runner) Do(ctx context.Context, t Target, c Case) (*Response, error) {
	var body io.Reader
	switch {
	case c.RawBody != "":
		body = strings.NewReader(c.RawBody)
	case c.Body != nil:
		b, err := json.Marshal(c.Body)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	method := c.Method
	if method == "" {
		method = http.MethodPost
	}
	// Path is appended verbatim so malformed paths reach the servers unchanged.
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(t.BaseURL, "/")+c.Path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range c.Cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return &Response{Status: resp.StatusCode, Headers: resp.Header, Raw: raw, Body: ParseBody(raw)}, nil
}

// ParseBody decodes a JSON document, falling back to JSON lines, then text.
func ParseBody(raw []byte) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(trimmed, &v); err == nil {
		return v
	}
	var lines []any
	for _, ln := range bytes.Split(trimmed, []byte("\n")) {
		ln = bytes.TrimSpace(ln)
		if len(ln) == 0 {
			continue
		}
		var item any
		if err := json.Unmarshal(ln, &item); err != nil {
			return string(trimmed)
		}
		lines = append(lines, item)
	}
	if len(lines) > 0 {
		return lines
	}
	return string(trimmed)
}

var (
	reUUID   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	reHex32  = regexp.MustCompile(`^[0-9a-f]{32}$`)
	reTime   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:?\d{2})?$`)
	reJWT    = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)
	tokenKey = regexp.MustCompile(`(?i)(token|secret|cookie|authorization)`)
	timeKey  = regexp.MustCompile(`(?i)(^|_)(time|timestamp|created|last_update|last_change|last_login|last_iteration|started|completed|first_seen|last_seen)(_|$)`)
)

// Normalize replaces non-deterministic values with stable placeholders.
func Normalize(v any) any { return normalize("", v) }

func normalize(key string, v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = normalize(k, e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalize(key, e)
		}
		return out
	case string:
		switch {
		case x != "" && tokenKey.MatchString(key):
			return "<TOKEN>"
		case reUUID.MatchString(x), reHex32.MatchString(x):
			return "<ID>"
		case reTime.MatchString(x):
			return "<TIME>"
		case reJWT.MatchString(x) && len(x) > 40:
			return "<TOKEN>"
		}
		return x
	case float64:
		// Epoch seconds/milliseconds under time-like keys.
		if timeKey.MatchString(key) && x > 1e9 {
			return "<TIME>"
		}
	}
	return v
}

// Compare diffs status, selected headers and normalized body of two responses.
func Compare(c Case, ref, cand *Response) []Mismatch {
	var out []Mismatch
	add := func(path, a, b string) { out = append(out, Mismatch{Case: c.Name, Path: path, Ref: a, Cand: b}) }
	if ref.Status != cand.Status {
		add("status", fmt.Sprint(ref.Status), fmt.Sprint(cand.Status))
	}
	for _, h := range append([]string{"Content-Type"}, c.CompareHeaders...) {
		a, b := normalizeHeader(h, ref.Headers.Get(h)), normalizeHeader(h, cand.Headers.Get(h))
		if a != b {
			add("header:"+h, a, b)
		}
	}
	ignore := map[string]bool{}
	for _, p := range c.IgnorePaths {
		ignore[p] = true
	}
	diff("body", Normalize(ref.Body), Normalize(cand.Body), ignore, add)
	return out
}

func normalizeHeader(name, v string) string {
	if strings.EqualFold(name, "Content-Type") {
		return strings.ToLower(strings.ReplaceAll(strings.SplitN(v, ";", 2)[0], " ", ""))
	}
	return v
}

func diff(path string, a, b any, ignore map[string]bool, add func(path, a, b string)) {
	if ignore[strings.TrimPrefix(path, "body.")] {
		return
	}
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			add(path, describe(a), describe(b))
			return
		}
		keys := map[string]struct{}{}
		for k := range x {
			keys[k] = struct{}{}
		}
		for k := range y {
			keys[k] = struct{}{}
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			p := path + "." + k
			if ignore[strings.TrimPrefix(p, "body.")] {
				continue
			}
			av, aok := x[k]
			bv, bok := y[k]
			switch {
			case !aok:
				add(p, "<missing>", describe(bv))
			case !bok:
				add(p, describe(av), "<missing>")
			default:
				diff(p, av, bv, ignore, add)
			}
		}
	case []any:
		y, ok := b.([]any)
		if !ok {
			add(path, describe(a), describe(b))
			return
		}
		if len(x) != len(y) {
			add(path+".length", fmt.Sprint(len(x)), fmt.Sprint(len(y)))
		}
		for i := 0; i < len(x) && i < len(y); i++ {
			diff(fmt.Sprintf("%s[%d]", path, i), x[i], y[i], ignore, add)
		}
	default:
		if describe(a) != describe(b) {
			add(path, describe(a), describe(b))
		}
	}
}

func describe(v any) string {
	if v == nil {
		return "null"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// Report renders mismatches as a readable multi-line report.
func Report(ms []Mismatch) string {
	if len(ms) == 0 {
		return "no mismatches"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d mismatch(es)\n", len(ms))
	for _, m := range ms {
		fmt.Fprintf(&sb, "  - %s\n", m)
	}
	return sb.String()
}

// ValidBaseURL reports whether s is an absolute http(s) URL.
func ValidBaseURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
