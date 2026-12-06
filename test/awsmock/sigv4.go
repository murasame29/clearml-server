package awsmock

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Verifier checks SigV4 signatures with its own implementation, independent of the SDK signer.
type Verifier struct {
	Store   *Store
	Service string
	Region  string
	// MaxSkew bounds |now - X-Amz-Date|; AWS uses 5 minutes.
	MaxSkew time.Duration
	Now     func() time.Time
}

// Denial is a rejected request with the AWS-style error code.
type Denial struct {
	Status int
	Code   string
	Msg    string
}

func (d *Denial) Error() string { return d.Code + ": " + d.Msg }

func deny(status int, code, format string, args ...any) *Denial {
	return &Denial{Status: status, Code: code, Msg: fmt.Sprintf(format, args...)}
}

// Verify authenticates r. The body is read and restored.
func (v *Verifier) Verify(r *http.Request) error {
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	auth := r.Header.Get("Authorization")
	const prefix = "AWS4-HMAC-SHA256 "
	if !strings.HasPrefix(auth, prefix) {
		return deny(http.StatusForbidden, "MissingAuthenticationToken", "request is not signed")
	}
	fields := map[string]string{}
	for _, part := range strings.Split(strings.TrimPrefix(auth, prefix), ",") {
		k, val, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok {
			fields[k] = val
		}
	}
	scope := strings.Split(fields["Credential"], "/")
	if len(scope) != 5 || scope[4] != "aws4_request" {
		return deny(http.StatusForbidden, "IncompleteSignature", "malformed credential scope")
	}
	accessKey, date, region, service := scope[0], scope[1], scope[2], scope[3]
	cred, ok := v.Store.Lookup(accessKey)
	if !ok {
		return deny(http.StatusForbidden, "InvalidClientTokenId", "unknown access key id")
	}
	if service != v.Service {
		return deny(http.StatusForbidden, "SignatureDoesNotMatch", "credential scope service %q, want %q", service, v.Service)
	}
	if v.Region != "" && region != v.Region {
		return deny(http.StatusForbidden, "SignatureDoesNotMatch", "credential scope region %q, want %q", region, v.Region)
	}
	amzDate := r.Header.Get("X-Amz-Date")
	signedAt, err := time.Parse("20060102T150405Z", amzDate)
	if err != nil || amzDate[:8] != date {
		return deny(http.StatusForbidden, "IncompleteSignature", "bad X-Amz-Date")
	}
	skew := v.MaxSkew
	if skew == 0 {
		skew = 5 * time.Minute
	}
	if d := now().Sub(signedAt); d > skew || -d > skew {
		return deny(http.StatusForbidden, "RequestTimeTooSkewed", "signature time %s is too far from now", amzDate)
	}
	if !now().Before(cred.Expiration) {
		return deny(http.StatusForbidden, "ExpiredToken", "the security token included in the request is expired")
	}
	if r.Header.Get("X-Amz-Security-Token") != cred.Token {
		return deny(http.StatusForbidden, "InvalidClientTokenId", "security token does not match the access key")
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return deny(http.StatusBadRequest, "BadRequest", "read body: %v", err)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	signedHeaders := strings.Split(fields["SignedHeaders"], ";")
	want := Sign(r, body, signedHeaders, cred.Secret, date, region, service, amzDate)
	if !hmac.Equal([]byte(want), []byte(fields["Signature"])) {
		return deny(http.StatusForbidden, "SignatureDoesNotMatch", "the request signature does not match")
	}
	for _, required := range []string{"host", "x-amz-date", "x-amz-security-token"} {
		if !contains(signedHeaders, required) {
			return deny(http.StatusForbidden, "SignatureDoesNotMatch", "header %s must be signed", required)
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// Sign computes the SigV4 signature of r for the named signed headers.
func Sign(r *http.Request, body []byte, signedHeaders []string, secret, date, region, service, amzDate string) string {
	var canonicalHeaders strings.Builder
	for _, name := range signedHeaders {
		var value string
		if name == "host" {
			value = r.Host
		} else {
			value = strings.Join(r.Header.Values(name), ",")
		}
		canonicalHeaders.WriteString(name + ":" + strings.Join(strings.Fields(value), " ") + "\n")
	}
	sum := sha256.Sum256(body)
	canonical := strings.Join([]string{
		r.Method,
		encodePath(r.URL.EscapedPath()),
		canonicalQuery(r.URL.Query()),
		canonicalHeaders.String(),
		strings.Join(signedHeaders, ";"),
		hex.EncodeToString(sum[:]),
	}, "\n")
	canonicalSum := sha256.Sum256([]byte(canonical))
	scope := strings.Join([]string{date, region, service, "aws4_request"}, "/")
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(canonicalSum[:])
	key := hmacSHA256([]byte("AWS4"+secret), date)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, service)
	key = hmacSHA256(key, "aws4_request")
	return hex.EncodeToString(hmacSHA256(key, toSign))
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

// encodePath URI-encodes an already escaped path once more, as non-S3 services require.
func encodePath(escaped string) string {
	if escaped == "" {
		return "/"
	}
	return uriEncode(escaped, false)
}

func canonicalQuery(q url.Values) string {
	var pairs []string
	for k, vals := range q {
		for _, val := range vals {
			pairs = append(pairs, uriEncode(k, true)+"="+uriEncode(val, true))
		}
	}
	sort.Strings(pairs)
	return strings.Join(pairs, "&")
}

func uriEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Proxy verifies SigV4 on every request and relays the verified ones to upstream.
func (v *Verifier) Proxy(upstream *url.URL) http.Handler {
	rp := httputil.NewSingleHostReverseProxy(upstream)
	director := rp.Director
	rp.Director = func(r *http.Request) {
		director(r)
		r.Host = upstream.Host
		for _, h := range []string{"Authorization", "X-Amz-Date", "X-Amz-Security-Token"} {
			r.Header.Del(h)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := v.Verify(r); err != nil {
			var d *Denial
			if !errors.As(err, &d) {
				d = deny(http.StatusForbidden, "AccessDenied", "%v", err)
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Amzn-ErrorType", d.Code)
			w.WriteHeader(d.Status)
			fmt.Fprintf(w, `{"message":%q}`, d.Msg)
			return
		}
		rp.ServeHTTP(w, r)
	})
}
