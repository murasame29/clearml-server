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
	"reflect"
	"regexp"
	"slices"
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
	// NoAuth sends the request without the session token.
	NoAuth bool
	// IgnorePaths lists dotted JSON paths excluded from comparison ("meta.trx").
	IgnorePaths []string
	// UnorderedPaths lists array paths compared as multisets. Use for fields
	// the Python server builds from a set, whose order depends on its hash seed.
	UnorderedPaths []string
	// Capture maps variable names to dotted JSON paths stored per target from
	// this response, e.g. {"task_id": "data.id"}. Later cases reference them as
	// {{task_id}}; each target substitutes its own captured value.
	Capture map[string]string
	// ExpectStatus is the HTTP status the reference must return; 0 skips the check.
	ExpectStatus int
	// Contains maps array paths to a value both responses must include, for paths
	// left out of the comparison because pre-existing data differs.
	Contains map[string]any
	// After runs sequentially once this case was sent, to check side effects.
	After []Case
	// CompareHeaders lists response headers compared in addition to Content-Type.
	CompareHeaders []string
	// Wait pauses before the request, e.g. for Elasticsearch to refresh after events.add.
	Wait time.Duration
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
	tokens    map[string]string
	vars      map[string]map[string]string
}

// NewRunner builds a Runner with a client that does not follow redirects.
func NewRunner(ref, cand Target) *Runner {
	return &Runner{Ref: ref, Cand: cand, Client: &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, tokens: map[string]string{}, vars: map[string]map[string]string{
		ref.Name: {}, cand.Name: {},
	}}
}

// Credentials are ClearML API key/secret used to open a session per target.
type Credentials struct {
	AccessKey string
	SecretKey string
}

// Login opens a session on both targets and stores each target's token.
func (r *Runner) Login(ctx context.Context, creds Credentials) error {
	for _, t := range []Target{r.Ref, r.Cand} {
		c := Case{Name: "auth.login", Method: http.MethodPost, Path: "/auth.login", Body: map[string]any{}, NoAuth: true}
		req, err := r.newRequest(ctx, t, c)
		if err != nil {
			return err
		}
		req.SetBasicAuth(creds.AccessKey, creds.SecretKey)
		resp, err := r.do(req)
		if err != nil {
			return fmt.Errorf("%s login: %w", t.Name, err)
		}
		token, ok := LookupPath(resp.Body, "data.token")
		if !ok {
			return fmt.Errorf("%s login: no token in response: %s", t.Name, describe(resp.Body))
		}
		r.tokens[t.Name] = fmt.Sprint(token)
	}
	return nil
}

// SetVar sets a substitution variable for one target.
func (r *Runner) SetVar(target, name, value string) {
	if r.vars[target] == nil {
		r.vars[target] = map[string]string{}
	}
	r.vars[target][name] = value
}

// Run executes the case and its After steps and returns all mismatches.
func (r *Runner) Run(ctx context.Context, c Case) ([]Mismatch, error) {
	var out []Mismatch
	refIDs, candIDs := newIDTable(), newIDTable()
	for _, step := range append([]Case{c}, c.After...) {
		time.Sleep(step.Wait)
		a, err := r.Do(ctx, r.Ref, step)
		if err != nil {
			return out, fmt.Errorf("reference %s: %w", step.Name, err)
		}
		if immature(a) {
			time.Sleep(1100 * time.Millisecond)
			a, err = r.Do(ctx, r.Ref, step)
			if err != nil {
				return out, fmt.Errorf("reference %s: %w", step.Name, err)
			}
		}
		b, err := r.Do(ctx, r.Cand, step)
		if err != nil {
			return out, fmt.Errorf("candidate %s: %w", step.Name, err)
		}
		if immature(b) {
			time.Sleep(1100 * time.Millisecond)
			b, err = r.Do(ctx, r.Cand, step)
			if err != nil {
				return out, fmt.Errorf("candidate %s: %w", step.Name, err)
			}
		}
		if err := checkExpected(step, a); err != nil {
			return out, fmt.Errorf("reference %s: %w", step.Name, err)
		}
		out = append(out, compareWith(step, a, b, refIDs, candIDs)...)
		for path, want := range step.Contains {
			if !containsValue(a.Body, path, want) {
				return out, fmt.Errorf("reference %s: %s does not contain %v: %s", step.Name, path, want, describe(a.Body))
			}
			if !containsValue(b.Body, path, want) {
				out = append(out, Mismatch{Case: step.Name, Path: path, Ref: fmt.Sprintf("contains %v", want), Cand: describe(b.Body)})
			}
		}
		if err := r.capture(r.Ref, step, a); err != nil {
			return out, err
		}
		if err := r.capture(r.Cand, step, b); err != nil {
			return out, err
		}
	}
	return out, nil
}

func containsValue(body any, path string, want any) bool {
	v, ok := LookupPath(body, path)
	items, isList := v.([]any)
	return ok && isList && slices.ContainsFunc(items, func(item any) bool { return reflect.DeepEqual(item, want) })
}

// checkExpected fails when the reference did not return the declared status
// or a result_code in meta that disagrees with it.
func checkExpected(c Case, resp *Response) error {
	if c.ExpectStatus == 0 {
		return nil
	}
	if resp.Status != c.ExpectStatus {
		return fmt.Errorf("status %d, expected %d: %s", resp.Status, c.ExpectStatus, describe(resp.Body))
	}
	if code, ok := LookupPath(resp.Body, "meta.result_code"); ok {
		if n, isNum := code.(float64); isNum && int(n) != c.ExpectStatus {
			return fmt.Errorf("meta.result_code %d, expected %d", int(n), c.ExpectStatus)
		}
	}
	return nil
}

func (r *Runner) capture(t Target, c Case, resp *Response) error {
	for name, path := range c.Capture {
		v, ok := LookupPath(resp.Body, path)
		if !ok {
			return fmt.Errorf("%s %s: capture %s: path %q missing in %s", t.Name, c.Name, name, path, describe(resp.Body))
		}
		r.SetVar(t.Name, name, fmt.Sprint(v))
	}
	return nil
}

// Do sends the case to one target.
func (r *Runner) Do(ctx context.Context, t Target, c Case) (*Response, error) {
	req, err := r.newRequest(ctx, t, c)
	if err != nil {
		return nil, err
	}
	return r.do(req)
}

func (r *Runner) newRequest(ctx context.Context, t Target, c Case) (*http.Request, error) {
	var missing []string
	subst := func(s string) string {
		out, m := substitute(s, r.vars[t.Name])
		missing = append(missing, m...)
		return out
	}
	var body io.Reader
	switch {
	case c.RawBody != "":
		body = strings.NewReader(subst(c.RawBody))
	case c.Body != nil:
		b, err := json.Marshal(c.Body)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader([]byte(subst(string(b))))
	}
	method := c.Method
	if method == "" {
		method = http.MethodPost
	}
	// Path is appended verbatim so malformed paths reach the servers unchanged.
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(t.BaseURL, "/")+subst(c.Path), body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range c.Headers {
		req.Header.Set(k, subst(v))
	}
	if req.Header.Get("X-Forwarded-For") == "" {
		// Both servers would otherwise observe different docker bridge IPs.
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
	}
	if !c.NoAuth {
		if _, explicit := req.Header["Authorization"]; !explicit {
			if token := r.tokens[t.Name]; token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
		}
	}
	for k, v := range c.Cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: subst(v)})
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s %s: unresolved variables %v", t.Name, c.Name, missing)
	}
	return req, nil
}

func (r *Runner) do(req *http.Request) (*Response, error) {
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

var reVar = regexp.MustCompile(`\{\{([A-Za-z0-9_]+)\}\}`)

// substitute replaces {{var}} and returns the names that had no value.
func substitute(s string, vars map[string]string) (string, []string) {
	var missing []string
	out := reVar.ReplaceAllStringFunc(s, func(m string) string {
		name := reVar.FindStringSubmatch(m)[1]
		if v, ok := vars[name]; ok {
			return v
		}
		missing = append(missing, name)
		return m
	})
	return out, missing
}

// LookupPath resolves a dotted path ("data.id", "data.items[0].name").
func LookupPath(v any, path string) (any, bool) {
	cur := v
	for part := range strings.SplitSeq(path, ".") {
		name := part
		var indexes []int
		for {
			i := strings.Index(name, "[")
			if i < 0 {
				break
			}
			j := strings.Index(name[i:], "]")
			if j < 0 {
				return nil, false
			}
			var idx int
			if _, err := fmt.Sscanf(name[i+1:i+j], "%d", &idx); err != nil {
				return nil, false
			}
			indexes = append(indexes, idx)
			name = name[:i] + name[i+j+1:]
		}
		if name != "" {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			cur, ok = m[name]
			if !ok {
				return nil, false
			}
		}
		for _, idx := range indexes {
			arr, ok := cur.([]any)
			if !ok || idx >= len(arr) {
				return nil, false
			}
			cur = arr[idx]
		}
	}
	return cur, true
}

func immature(resp *Response) bool {
	return resp != nil && resp.Status == http.StatusUnauthorized && strings.Contains(string(resp.Raw), "not yet valid (iat)")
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
	for ln := range bytes.SplitSeq(trimmed, []byte("\n")) {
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
	reUUID     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	reHex32    = regexp.MustCompile(`^[0-9a-f]{32}$`)
	reUUIDAny  = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	reHex32Any = regexp.MustCompile(`[0-9a-f]{32}`)
	reTime     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:?\d{2})?$`)
	reJWT      = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)
	tokenKey   = regexp.MustCompile(`(?i)(token|secret|cookie|authorization)`)
	timeKey    = regexp.MustCompile(`(?i)(^|_)(time|timestamp|created|last_update|last_change|last_login|last_iteration|started|completed|first_seen|last_seen)(_|$)`)
)

// idTable numbers entity IDs in order of first appearance, so a server that
// returns a different entity where the other returned the same one differs.
type idTable struct{ seen map[string]int }

func newIDTable() *idTable { return &idTable{seen: map[string]int{}} }

func (t *idTable) placeholder(id string) string {
	n, ok := t.seen[id]
	if !ok {
		n = len(t.seen) + 1
		t.seen[id] = n
	}
	return fmt.Sprintf("<ID#%d>", n)
}

// timeClass keeps a timestamp's layout (separator, zone style, 3 digit or full
// fraction) and drops its value. Python omits a zero fraction, so no fraction
// counts as the full layout.
func timeClass(s string) string {
	m := reTime.FindStringSubmatch(s)
	sep := "T"
	if strings.Contains(s, " ") {
		sep = " "
	}
	frac := "full"
	if len(m[1]) == 4 {
		frac = "ms"
	}
	zone := m[2]
	if zone == "" {
		zone = "naive"
	}
	return fmt.Sprintf("<TIME sep=%q frac=%s zone=%s>", sep, frac, zone)
}

// Normalize replaces non-deterministic values with stable placeholders; IDs are
// numbered by first appearance.
func Normalize(v any) any { return normalize(newIDTable(), "", v) }

func normalize(ids *idTable, key string, v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out[k] = normalize(ids, k, x[k])
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalize(ids, key, e)
		}
		return out
	case string:
		switch {
		case x != "" && tokenKey.MatchString(key):
			return "<TOKEN>"
		case reUUID.MatchString(x), reHex32.MatchString(x):
			return ids.placeholder(x)
		case reTime.MatchString(x):
			return timeClass(x)
		case reJWT.MatchString(x) && len(x) > 40:
			return "<TOKEN>"
		}
		x = reUUIDAny.ReplaceAllStringFunc(x, ids.placeholder)
		x = reHex32Any.ReplaceAllStringFunc(x, ids.placeholder)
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
	return compareWith(c, ref, cand, newIDTable(), newIDTable())
}

func compareWith(c Case, ref, cand *Response, refIDs, candIDs *idTable) []Mismatch {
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
	unordered := map[string]bool{}
	for _, p := range c.UnorderedPaths {
		unordered[p] = true
	}
	diff("body", normalize(refIDs, "", ref.Body), normalize(candIDs, "", cand.Body), ignore, unordered, add)
	return out
}

func normalizeHeader(name, v string) string {
	if strings.EqualFold(name, "Content-Type") {
		return strings.ToLower(strings.ReplaceAll(strings.SplitN(v, ";", 2)[0], " ", ""))
	}
	return v
}

func diff(path string, a, b any, ignore, unordered map[string]bool, add func(path, a, b string)) {
	trimmed := strings.TrimPrefix(path, "body.")
	if ignore[trimmed] {
		return
	}
	if unordered[trimmed] {
		compareUnordered(path, a, b, add)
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
				diff(p, av, bv, ignore, unordered, add)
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
			diff(fmt.Sprintf("%s[%d]", path, i), x[i], y[i], ignore, unordered, add)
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

func compareUnordered(path string, a, b any, add func(path, a, b string)) {
	as, aok := a.([]any)
	bs, bok := b.([]any)
	if !aok || !bok {
		if describe(a) != describe(b) {
			add(path, describe(a), describe(b))
		}
		return
	}
	left := make([]string, len(as))
	right := make([]string, len(bs))
	for i := range as {
		left[i] = describe(as[i])
	}
	for i := range bs {
		right[i] = describe(bs[i])
	}
	sort.Strings(left)
	sort.Strings(right)
	if len(left) != len(right) {
		add(path+".length", fmt.Sprint(len(left)), fmt.Sprint(len(right)))
	}
	for i := 0; i < len(left) && i < len(right); i++ {
		if left[i] != right[i] {
			add(path, strings.Join(left, "|"), strings.Join(right, "|"))
			return
		}
	}
}
