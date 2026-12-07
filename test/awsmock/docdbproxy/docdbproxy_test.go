package docdbproxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const stsXML = `<GetCallerIdentityResponse><GetCallerIdentityResult><Arn>%s</Arn></GetCallerIdentityResult></GetCallerIdentityResponse>`

func fakeSTS(t *testing.T, arn string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "sts.ap-northeast-1.amazonaws.com" || r.Header.Get("X-MongoDB-Server-Nonce") == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(strings.Replace(stsXML, "%s", arn, 1)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

const auth = "AWS4-HMAC-SHA256 Credential=AKIA/20261207/ap-northeast-1/sts/aws4_request, SignedHeaders=content-length;content-type;host;x-amz-date;x-mongodb-gs2-cb-flag;x-mongodb-server-nonce, Signature=00"

func newServer(sts *httptest.Server, now time.Time) *Server {
	return &Server{
		STSURL: sts.URL, STSHost: "sts.ap-northeast-1.amazonaws.com",
		AllowedRoleARNs: []string{"arn:aws:iam::123456789012:role/clearml"},
		Now:             func() time.Time { return now },
	}
}

func TestVerifyAcceptsAllowedRole(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	s := newServer(fakeSTS(t, "arn:aws:sts::123456789012:assumed-role/clearml/session-1", http.StatusOK), now)
	got, err := s.verify(context.Background(), auth, "20261207T010000Z", "tok", []byte("nonce"))
	if err != nil || got != "arn:aws:iam::123456789012:role/clearml" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestVerifyRejections(t *testing.T) {
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	cases := map[string]struct {
		arn    string
		status int
		auth   string
		date   string
	}{
		"other role":         {"arn:aws:sts::123456789012:assumed-role/other/s", http.StatusOK, auth, "20261207T010000Z"},
		"sts says forbidden": {"arn:aws:sts::123456789012:assumed-role/clearml/s", http.StatusForbidden, auth, "20261207T010000Z"},
		"nonce not signed":   {"arn:aws:sts::123456789012:assumed-role/clearml/s", http.StatusOK, strings.Replace(auth, ";x-mongodb-server-nonce", "", 1), "20261207T010000Z"},
		"stale signature":    {"arn:aws:sts::123456789012:assumed-role/clearml/s", http.StatusOK, auth, "20261207T004000Z"},
		"future signature":   {"arn:aws:sts::123456789012:assumed-role/clearml/s", http.StatusOK, auth, "20261207T012000Z"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newServer(fakeSTS(t, c.arn, c.status), now)
			if _, err := s.verify(context.Background(), c.auth, c.date, "", []byte("nonce")); err == nil {
				t.Fatal("expected a rejection")
			}
		})
	}
}
