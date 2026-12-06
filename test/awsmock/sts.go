// Package awsmock provides local stand-ins for the AWS control points the server authenticates against:
// an STS endpoint that issues temporary credentials and a SigV4 verifying proxy. See docs/aws/local-verification.md.
package awsmock

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Credential is one issued temporary credential.
type Credential struct {
	AccessKeyID string
	Secret      string
	Token       string
	Expiration  time.Time
	RoleARN     string
}

// Store remembers issued credentials so the verifying proxy can look the secret up.
type Store struct {
	mu    sync.Mutex
	creds map[string]Credential
	// TTL is the lifetime of newly issued credentials. The minimum honoured by the SDK is 15 minutes unless the mock is told otherwise.
	TTL time.Duration
	Now func() time.Time
	// ExpectedToken, when set, must equal the web identity token presented to STS.
	ExpectedToken string
	// Issued counts AssumeRoleWithWebIdentity calls.
	issued int
}

// NewStore returns a store issuing credentials valid for ttl.
func NewStore(ttl time.Duration) *Store {
	return &Store{creds: map[string]Credential{}, TTL: ttl, Now: time.Now}
}

// Issued returns how many credentials STS handed out.
func (s *Store) Issued() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.issued
}

// Lookup returns the credential for an access key id.
func (s *Store) Lookup(accessKeyID string) (Credential, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.creds[accessKeyID]
	return c, ok
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

func (s *Store) issue(roleARN string) Credential {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := Credential{
		AccessKeyID: "ASIA" + randomHex(8),
		Secret:      base64.StdEncoding.EncodeToString([]byte(randomHex(15))),
		Token:       "mock-session-" + randomHex(16),
		Expiration:  s.Now().Add(s.TTL).UTC(),
		RoleARN:     roleARN,
	}
	s.creds[c.AccessKeyID] = c
	s.issued++
	return c
}

type stsResponse struct {
	XMLName xml.Name `xml:"https://sts.amazonaws.com/doc/2011-06-15/ AssumeRoleWithWebIdentityResponse"`
	Result  struct {
		Credentials struct {
			AccessKeyID     string `xml:"AccessKeyId"`
			SecretAccessKey string
			SessionToken    string
			Expiration      string
		}
		AssumedRoleUser struct {
			AssumedRoleID string `xml:"AssumedRoleId"`
			Arn           string
		}
		SubjectFromWebIdentityToken string
	} `xml:"AssumeRoleWithWebIdentityResult"`
	Metadata struct {
		RequestID string `xml:"RequestId"`
	} `xml:"ResponseMetadata"`
}

// STSHandler serves AssumeRoleWithWebIdentity the way sts.amazonaws.com does for IRSA.
func (s *Store) STSHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.Method != http.MethodPost {
			stsError(w, http.StatusBadRequest, "InvalidAction", "POST form required")
			return
		}
		if r.PostForm.Get("Action") != "AssumeRoleWithWebIdentity" {
			stsError(w, http.StatusBadRequest, "InvalidAction", "only AssumeRoleWithWebIdentity is mocked")
			return
		}
		role, token := r.PostForm.Get("RoleArn"), r.PostForm.Get("WebIdentityToken")
		if !strings.HasPrefix(role, "arn:aws:iam::") {
			stsError(w, http.StatusBadRequest, "ValidationError", "RoleArn is invalid")
			return
		}
		sub, err := checkJWT(token, s.Now())
		if err != nil {
			stsError(w, http.StatusBadRequest, "InvalidIdentityToken", err.Error())
			return
		}
		if s.ExpectedToken != "" && token != s.ExpectedToken {
			stsError(w, http.StatusForbidden, "AccessDenied", "web identity token does not match the trusted issuer")
			return
		}
		c := s.issue(role)
		var out stsResponse
		out.Result.Credentials.AccessKeyID = c.AccessKeyID
		out.Result.Credentials.SecretAccessKey = c.Secret
		out.Result.Credentials.SessionToken = c.Token
		out.Result.Credentials.Expiration = c.Expiration.Format(time.RFC3339)
		out.Result.AssumedRoleUser.Arn = fmt.Sprintf("%s/%s", strings.Replace(role, ":role/", ":assumed-role/", 1), r.PostForm.Get("RoleSessionName"))
		out.Result.AssumedRoleUser.AssumedRoleID = "AROAMOCK:" + r.PostForm.Get("RoleSessionName")
		out.Result.SubjectFromWebIdentityToken = sub
		out.Metadata.RequestID = randomHex(8)
		w.Header().Set("Content-Type", "text/xml")
		_ = xml.NewEncoder(w).Encode(out)
	})
}

func stsError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<ErrorResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><Error><Type>Sender</Type><Code>%s</Code><Message>%s</Message></Error></ErrorResponse>`, code, xmlEscape(msg))
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// checkJWT validates only the shape and exp of the token; the mock does not verify the issuer signature.
func checkJWT(token string, now time.Time) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("token is not a JWT")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("token payload is not base64url")
	}
	var claims struct {
		Sub string `json:"sub"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil || claims.Sub == "" {
		return "", fmt.Errorf("token payload has no sub claim")
	}
	if claims.Exp != 0 && now.Unix() > claims.Exp {
		return "", fmt.Errorf("token is expired")
	}
	return claims.Sub, nil
}
