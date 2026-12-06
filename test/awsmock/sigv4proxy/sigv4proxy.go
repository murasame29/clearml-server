// Package sigv4proxy puts SigV4 header authentication in front of a mock that does not check it (moto)
// or in front of a real data plane such as OpenSearch. It recomputes the signature of each request from the
// secret the STS mock issued and rejects bad signatures, stale requests, the wrong signing service or region,
// a body that differs from its signed hash and, when configured, a forged session token or an old credential;
// verified requests are relayed unchanged.
// Unsigned AssumeRoleWithWebIdentity calls pass, as they do on AWS. See test/awsmock/README.md.
package sigv4proxy

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearml/clearml-server/test/awsmock/mockkit"
)

const maxSkew = 15 * time.Minute

// Handler verifies requests signed for Service and relays them to Upstream.
type Handler struct {
	Service  string
	Upstream *url.URL
	Secrets  mockkit.SecretLookup
	Now      func() time.Time
	// AllowUnsignedSTSAssume lets AssumeRoleWithWebIdentity through without a signature.
	AllowUnsignedSTSAssume bool
	// Region, when set, is the only credential scope region accepted.
	Region string
	// SessionTokens, when set, makes the proxy require the X-Amz-Security-Token that was issued with the access key.
	SessionTokens mockkit.SessionTokenLookup
	// MaxCredentialAge, when positive, rejects an access key this long after the proxy first saw it. moto does not
	// expose the expiry it issued, so tests give the SDK a matching DurationSeconds.
	MaxCredentialAge time.Duration

	mu        sync.Mutex
	firstSeen map[string]time.Time
}

type verifyError struct {
	code string
	msg  string
}

func (e *verifyError) Error() string { return e.msg }

func fail(code, format string, args ...any) error {
	return &verifyError{code: code, msg: fmt.Sprintf(format, args...)}
}

var authRe = regexp.MustCompile(`^AWS4-HMAC-SHA256 Credential=([^/]+)/(\d{8})/([^/]+)/([^/]+)/aws4_request, ?SignedHeaders=([^,]+), ?Signature=([0-9a-f]+)$`)

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if r.Header.Get("Authorization") == "" && h.AllowUnsignedSTSAssume && strings.Contains(string(body), "Action=AssumeRoleWithWebIdentity") {
		h.relay(w, r)
		return
	}
	if err := h.verify(r.Context(), r, body); err != nil {
		code := "SignatureDoesNotMatch"
		if ve, ok := errors.AsType[*verifyError](err); ok {
			code = ve.code
		}
		w.Header().Set("X-Amzn-ErrorType", code)
		http.Error(w, fmt.Sprintf("<Error><Code>%s</Code><Message>%v</Message></Error>", code, err), http.StatusForbidden)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	h.relay(w, r)
}

func (h *Handler) relay(w http.ResponseWriter, r *http.Request) {
	httputil.NewSingleHostReverseProxy(h.Upstream).ServeHTTP(w, r)
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Handler) verify(ctx context.Context, r *http.Request, body []byte) error {
	m := authRe.FindStringSubmatch(r.Header.Get("Authorization"))
	if m == nil {
		return fail("MissingAuthenticationToken", "missing or malformed Authorization header")
	}
	accessKey, scopeDate, region, service, signedHeaders, signature := m[1], m[2], m[3], m[4], m[5], m[6]
	if service != h.Service {
		return fail("SignatureDoesNotMatch", "credential scope service %q, expected %q", service, h.Service)
	}
	if h.Region != "" && region != h.Region {
		return fail("SignatureDoesNotMatch", "credential scope region %q, expected %q", region, h.Region)
	}
	amzDate := r.Header.Get("X-Amz-Date")
	signedAt, err := time.Parse("20060102T150405Z", amzDate)
	if err != nil || amzDate[:8] != scopeDate {
		return fail("IncompleteSignature", "bad X-Amz-Date")
	}
	if d := h.now().Sub(signedAt); d > maxSkew || d < -maxSkew {
		return fail("RequestTimeTooSkewed", "request time %s is outside the %s window", signedAt, maxSkew)
	}
	secret, err := h.Secrets(ctx, accessKey)
	if err != nil {
		return fail("InvalidClientTokenId", "%v", err)
	}
	if err := h.checkCredential(ctx, accessKey, r.Header.Get("X-Amz-Security-Token")); err != nil {
		return err
	}
	bodySum := sha256.Sum256(body)
	bodyHash := hex.EncodeToString(bodySum[:])
	payloadHash := r.Header.Get("X-Amz-Content-Sha256")
	switch {
	case payloadHash == "":
		payloadHash = bodyHash
	case payloadHash != "UNSIGNED-PAYLOAD" && !strings.HasPrefix(payloadHash, "STREAMING-") && payloadHash != bodyHash:
		return fail("XAmzContentSHA256Mismatch", "x-amz-content-sha256 does not match the request body")
	}
	names := strings.Split(signedHeaders, ";")
	var canonicalHeaders strings.Builder
	for _, n := range names {
		fmt.Fprintf(&canonicalHeaders, "%s:%s\n", n, headerValue(r, n))
	}
	canonical := strings.Join([]string{
		r.Method, canonicalPath(h.Service, r.URL), canonicalQuery(r.URL.Query()),
		canonicalHeaders.String(), signedHeaders, payloadHash,
	}, "\n")
	sum := sha256.Sum256([]byte(canonical))
	scope := strings.Join([]string{scopeDate, region, service, "aws4_request"}, "/")
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	k := hmacSHA256([]byte("AWS4"+secret), scopeDate)
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, service)
	k = hmacSHA256(k, "aws4_request")
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(hmacSHA256(k, toSign))), []byte(signature)) != 1 {
		return fail("SignatureDoesNotMatch", "the request signature we calculated does not match the signature you provided")
	}
	return nil
}

func (h *Handler) checkCredential(ctx context.Context, accessKey, token string) error {
	if h.SessionTokens != nil {
		want, err := h.SessionTokens(ctx, accessKey)
		if err != nil {
			return fail("InvalidClientTokenId", "%v", err)
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(token)) != 1 {
			return fail("InvalidClientTokenId", "the security token included in the request is invalid")
		}
	}
	if h.MaxCredentialAge > 0 {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.firstSeen == nil {
			h.firstSeen = map[string]time.Time{}
		}
		first, ok := h.firstSeen[accessKey]
		if !ok {
			first = time.Now()
			h.firstSeen[accessKey] = first
		}
		if time.Since(first) > h.MaxCredentialAge {
			return fail("ExpiredToken", "the security token included in the request is expired")
		}
	}
	return nil
}

func headerValue(r *http.Request, name string) string {
	if name == "host" {
		return r.Host
	}
	return strings.Join(strings.Fields(strings.Join(r.Header.Values(name), ",")), " ")
}

func canonicalPath(service string, u *url.URL) string {
	p := u.EscapedPath()
	if p == "" {
		return "/"
	}
	if service == "s3" {
		return p
	}
	return (&url.URL{Path: p}).EscapedPath()
}

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, escape(k)+"="+escape(v))
		}
	}
	return strings.Join(parts, "&")
}

func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}
