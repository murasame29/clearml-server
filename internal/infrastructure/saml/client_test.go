package saml_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"maps"
	"math/big"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"

	"github.com/clearml/clearml-server/internal/application/sso"
	"github.com/clearml/clearml-server/internal/infrastructure/saml"
)

var now = time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)

const (
	acsURL   = "https://clearml.example/api/sso/saml/kc/acs"
	spEntity = "https://clearml.example/api/sso/saml/kc/metadata"
	idpEntID = "https://idp.example/realms/clearml"
)

type signer struct {
	ctx  *dsig.SigningContext
	cert []byte
}

func newSigner(t *testing.T) signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "idp.example"},
		NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := dsig.NewSigningContext(key, [][]byte{der})
	if err != nil {
		t.Fatal(err)
	}
	// Identity providers sign with exclusive canonicalization so that an assertion verifies inside any response.
	ctx.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	return signer{ctx: ctx, cert: der}
}

func (s signer) pem() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.cert}))
}

type resp struct {
	id           string
	assertionID  string
	inResponseTo string
	nameID       string
	nameFormat   string
	audience     string
	recipient    string
	destination  string
	notBefore    time.Time
	notOnOrAfter time.Time
	issueInstant time.Time
	attrs        map[string][]string
	extraAsserts int
	sign         string // response, assertion or none
}

func defaults() resp {
	return resp{
		id: "_resp1", assertionID: "_assert1", inResponseTo: "_req1", nameID: "ada@example.com",
		nameFormat: "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress", audience: spEntity, recipient: acsURL, destination: acsURL,
		notBefore: now.Add(-time.Minute), notOnOrAfter: now.Add(4 * time.Minute), issueInstant: now.Add(-10 * time.Second),
		attrs: map[string][]string{"email": {"ada@example.com"}, "groups": {"admins", "ml"}}, sign: "response",
	}
}

func ts(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

func (r resp) assertionXML() string {
	var attrs strings.Builder
	for _, name := range slices.Sorted(maps.Keys(r.attrs)) {
		values := r.attrs[name]
		fmt.Fprintf(&attrs, `<saml:Attribute Name="%s">`, name)
		for _, v := range values {
			fmt.Fprintf(&attrs, `<saml:AttributeValue>%s</saml:AttributeValue>`, v)
		}
		attrs.WriteString(`</saml:Attribute>`)
	}
	inResp := ""
	if r.inResponseTo != "" {
		inResp = fmt.Sprintf(` InResponseTo="%s"`, r.inResponseTo)
	}
	aud := ""
	if r.audience != "" {
		aud = fmt.Sprintf(`<saml:AudienceRestriction><saml:Audience>%s</saml:Audience></saml:AudienceRestriction>`, r.audience)
	}
	return fmt.Sprintf(`<saml:Assertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="%s" IssueInstant="%s" Version="2.0">`+
		`<saml:Issuer>%s</saml:Issuer>`+
		`<saml:Subject><saml:NameID Format="%s">%s</saml:NameID><saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer">`+
		`<saml:SubjectConfirmationData NotOnOrAfter="%s" Recipient="%s"%s/></saml:SubjectConfirmation></saml:Subject>`+
		`<saml:Conditions NotBefore="%s" NotOnOrAfter="%s">%s</saml:Conditions>`+
		`<saml:AuthnStatement AuthnInstant="%s" SessionIndex="idx-1"><saml:AuthnContext><saml:AuthnContextClassRef>urn:oasis:names:tc:SAML:2.0:ac:classes:Password</saml:AuthnContextClassRef></saml:AuthnContext></saml:AuthnStatement>`+
		`<saml:AttributeStatement>%s</saml:AttributeStatement></saml:Assertion>`,
		r.assertionID, ts(r.issueInstant), idpEntID, r.nameFormat, r.nameID, ts(r.notOnOrAfter), r.recipient, inResp,
		ts(r.notBefore), ts(r.notOnOrAfter), aud, ts(r.issueInstant), attrs.String())
}

func (r resp) xml() string {
	inResp := ""
	if r.inResponseTo != "" {
		inResp = fmt.Sprintf(` InResponseTo="%s"`, r.inResponseTo)
	}
	body := r.assertionXML()
	for i := 0; i < r.extraAsserts; i++ {
		other := r
		other.assertionID = fmt.Sprintf("_extra%d", i)
		other.nameID = "admin@example.com"
		body += other.assertionXML()
	}
	return fmt.Sprintf(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" `+
		`ID="%s" Version="2.0" IssueInstant="%s" Destination="%s"%s><saml:Issuer>%s</saml:Issuer>`+
		`<samlp:Status><samlp:StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"/></samlp:Status>%s</samlp:Response>`,
		r.id, ts(r.issueInstant), r.destination, inResp, idpEntID, body)
}

// encode signs the response as requested and returns the form value.
func (r resp) encode(t *testing.T, s signer) string {
	t.Helper()
	source := r.xml()
	if r.sign == "assertion" {
		plain := r.assertionXML()
		adoc := etree.NewDocument()
		if err := adoc.ReadFromString(plain); err != nil {
			t.Fatal(err)
		}
		signed, err := s.ctx.SignEnveloped(adoc.Root())
		if err != nil {
			t.Fatal(err)
		}
		adoc.SetRoot(signed)
		signedXML, err := adoc.WriteToString()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(source, plain) {
			t.Fatal("the assertion is not found in the response")
		}
		source = strings.Replace(source, plain, signedXML, 1)
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromString(source); err != nil {
		t.Fatal(err)
	}
	root := doc.Root()
	switch r.sign {
	case "response":
		signed, err := s.ctx.SignEnveloped(root)
		if err != nil {
			t.Fatal(err)
		}
		doc.SetRoot(signed)
	}
	out, err := doc.WriteToString()
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString([]byte(out))
}

func newClient(t *testing.T, s signer, mutate func(*sso.ProviderConfig)) *saml.Client {
	t.Helper()
	settings := sso.Settings{Enabled: true, BaseURL: "https://clearml.example/api"}
	cfg := sso.ProviderConfig{
		ID: "kc", IDPEntityID: idpEntID, IDPSSOURL: "https://idp.example/realms/clearml/protocol/saml",
		IDPSLOURL: "https://idp.example/realms/clearml/protocol/saml/slo", IDPCertificates: []string{s.pem()},
	}
	if mutate != nil {
		mutate(&cfg)
	}
	c, err := saml.New(saml.Options{Settings: settings, Config: cfg.WithDefaults(settings, "c1"), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func parse(t *testing.T, c *saml.Client, encoded string) (*sso.Assertion, string) {
	t.Helper()
	a, err := c.ParseResponse(context.Background(), encoded)
	if err != nil {
		t.Logf("rejected: %v", err)
		f, ok := err.(*sso.Failure)
		if !ok {
			t.Fatalf("error %T is not a *sso.Failure: %v", err, err)
		}
		return nil, f.Code
	}
	return a, ""
}

func TestValidResponse(t *testing.T) {
	s := newSigner(t)
	c := newClient(t, s, nil)
	for _, mode := range []string{"response", "assertion"} {
		r := defaults()
		r.sign = mode
		a, code := parse(t, c, r.encode(t, s))
		if a == nil {
			t.Fatalf("%s signature: rejected with %s", mode, code)
		}
		if a.NameID != "ada@example.com" || a.InResponseTo != "_req1" || a.ID != "_assert1" || a.SessionIndex != "idx-1" ||
			len(a.Attributes["groups"]) != 2 || a.Issuer != idpEntID {
			t.Fatalf("assertion = %+v", a)
		}
	}
}

func TestRejectedResponses(t *testing.T) {
	s := newSigner(t)
	other := newSigner(t)
	cases := map[string]struct {
		mutate func(*resp)
		signer signer
		code   string
	}{
		"unsigned":            {func(r *resp) { r.sign = "none" }, s, sso.CodeInvalidResponse},
		"wrong signing key":   {func(r *resp) {}, other, sso.CodeInvalidResponse},
		"expired":             {func(r *resp) { r.notOnOrAfter = now.Add(-2 * time.Minute); r.issueInstant = now.Add(-3 * time.Minute) }, s, sso.CodeExpired},
		"not yet valid":       {func(r *resp) { r.notBefore = now.Add(5 * time.Minute) }, s, sso.CodeExpired},
		"stale issue instant": {func(r *resp) { r.issueInstant = now.Add(-time.Hour) }, s, sso.CodeExpired},
		"wrong audience":      {func(r *resp) { r.audience = "https://other.example/metadata" }, s, sso.CodeInvalidResponse},
		"missing audience":    {func(r *resp) { r.audience = "" }, s, sso.CodeInvalidResponse},
		"wrong recipient":     {func(r *resp) { r.recipient = "https://evil.example/acs" }, s, sso.CodeInvalidResponse},
		"wrong destination":   {func(r *resp) { r.destination = "https://evil.example/acs" }, s, sso.CodeInvalidResponse},
		"two assertions":      {func(r *resp) { r.extraAsserts = 1 }, s, sso.CodeInvalidResponse},
		"missing name id":     {func(r *resp) { r.nameID = "" }, s, sso.CodeInvalidResponse},
		"signed assertion only, forged second assertion": {
			func(r *resp) { r.sign = "assertion"; r.extraAsserts = 1 }, s, sso.CodeInvalidResponse},
	}
	for name, tc := range cases {
		r := defaults()
		tc.mutate(&r)
		c := newClient(t, s, nil)
		if a, code := parse(t, c, r.encode(t, tc.signer)); a != nil || code != tc.code {
			t.Errorf("%s: got assertion %v, code %q; want code %q", name, a, code, tc.code)
		}
	}
}

func TestTamperedResponseIsRejected(t *testing.T) {
	s := newSigner(t)
	c := newClient(t, s, nil)
	for _, mode := range []string{"response", "assertion"} {
		r := defaults()
		r.sign = mode
		raw, _ := base64.StdEncoding.DecodeString(r.encode(t, s))
		forged := strings.Replace(string(raw), ">ada@example.com</saml:NameID>", ">root@example.com</saml:NameID>", 1)
		if forged == string(raw) {
			t.Fatal("the test did not change the document")
		}
		if a, code := parse(t, c, base64.StdEncoding.EncodeToString([]byte(forged))); a != nil || code == "" {
			t.Errorf("%s signature: a modified NameID must be rejected", mode)
		}
	}
	r := defaults()
	raw, _ := base64.StdEncoding.DecodeString(r.encode(t, s))
	// An assertion appended to a signed response changes the signed content.
	extra := defaults()
	extra.assertionID, extra.nameID = "_evil", "admin@example.com"
	injected := strings.Replace(string(raw), "</samlp:Response>", extra.assertionXML()+"</samlp:Response>", 1)
	if a, _ := parse(t, c, base64.StdEncoding.EncodeToString([]byte(injected))); a != nil {
		t.Error("an injected assertion must be rejected")
	}
}

func TestClockSkew(t *testing.T) {
	s := newSigner(t)
	r := defaults()
	r.notOnOrAfter = now.Add(-30 * time.Second)
	r.issueInstant = now.Add(-100 * time.Second)
	enc := r.encode(t, s)
	if a, code := parse(t, newClient(t, s, nil), enc); a == nil {
		t.Fatalf("30s past NotOnOrAfter is inside the default 60s skew, got %s", code)
	}
	zero := 0
	if a, _ := parse(t, newClient(t, s, func(c *sso.ProviderConfig) { c.ClockSkewSec = &zero }), enc); a != nil {
		t.Fatal("without skew the assertion is expired")
	}
	future := defaults()
	future.notBefore = now.Add(30 * time.Second)
	if a, code := parse(t, newClient(t, s, nil), future.encode(t, s)); a == nil {
		t.Fatalf("30s before NotBefore is inside the skew, got %s", code)
	}
}

func TestInResponseToFromSubjectConfirmation(t *testing.T) {
	s := newSigner(t)
	c := newClient(t, s, nil)
	r := defaults()
	r.inResponseTo = ""
	if a, code := parse(t, c, r.encode(t, s)); a == nil || a.InResponseTo != "" {
		t.Fatalf("an unsolicited response must parse with an empty InResponseTo: %v %s", a, code)
	}
}

func TestMetadataAndAuthnRequest(t *testing.T) {
	s := newSigner(t)
	c := newClient(t, s, nil)
	md, err := c.Metadata(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`entityID="` + spEntity + `"`, acsURL, "HTTP-POST", `WantAssertionsSigned="true"`} {
		if !strings.Contains(string(md), want) {
			t.Errorf("metadata lacks %q:\n%s", want, md)
		}
	}
	req, err := c.NewAuthnRequest(context.Background(), "relay-1")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(req.URL)
	if err != nil || u.Host != "idp.example" || u.Query().Get("RelayState") != "relay-1" || u.Query().Get("SAMLRequest") == "" || !strings.HasPrefix(req.ID, "_") {
		t.Fatalf("request = %+v (%v)", req, err)
	}
	if u.Query().Get("Signature") != "" {
		t.Fatal("requests are only signed on demand")
	}
	post := newClient(t, s, func(c *sso.ProviderConfig) { c.SSOBinding = "post" })
	form, err := post.NewAuthnRequest(context.Background(), "relay-2")
	if err != nil || !strings.Contains(string(form.HTML), "SAMLRequest") || !strings.Contains(string(form.HTML), "relay-2") {
		t.Fatalf("post binding = %+v, %v", form, err)
	}
}

func TestMetadataParsing(t *testing.T) {
	s := newSigner(t)
	cert := base64.StdEncoding.EncodeToString(s.cert)
	md := fmt.Sprintf(`<md:EntitiesDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" xmlns:ds="http://www.w3.org/2000/09/xmldsig#">`+
		`<md:EntityDescriptor entityID="%s"><md:IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">`+
		`<md:KeyDescriptor use="signing"><ds:KeyInfo><ds:X509Data><ds:X509Certificate>
		%s
		</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>`+
		`<md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://idp.example/post"/>`+
		`<md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://idp.example/redirect"/>`+
		`</md:IDPSSODescriptor></md:EntityDescriptor></md:EntitiesDescriptor>`, idpEntID, cert)
	settings := sso.Settings{Enabled: true, BaseURL: "https://clearml.example/api"}
	cfg := sso.ProviderConfig{ID: "kc", IDPMetadataXML: md}.WithDefaults(settings, "c1")
	c, err := saml.New(saml.Options{Settings: settings, Config: cfg, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	req, err := c.NewAuthnRequest(context.Background(), "r")
	if err != nil || !strings.HasPrefix(req.URL, "https://idp.example/redirect?") {
		t.Fatalf("request = %+v, %v", req, err)
	}
	if a, code := parse(t, c, defaults().encode(t, s)); a == nil {
		t.Fatalf("a response signed by the metadata certificate must verify, got %s", code)
	}
}

func writeSPKeyPair(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "clearml.example"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile = dir+"/sp.crt", dir+"/sp.key"
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func TestLogoutRequestNeedsSLOURL(t *testing.T) {
	s := newSigner(t)
	certFile, keyFile := writeSPKeyPair(t)
	withKey := func(c *sso.ProviderConfig) {
		c.SPCertificateFile, c.SPPrivateKeyFile, c.SLOEnabled = certFile, keyFile, true
	}
	c := newClient(t, s, withKey)
	md, err := c.Metadata(context.Background())
	if err != nil || strings.Contains(string(md), "SingleLogoutService") || !strings.Contains(string(md), `use="encryption"`) {
		t.Fatalf("metadata with an SP key must list the key and no SLO endpoint: %v\n%s", err, md)
	}
	red, err := c.NewLogoutRequest(context.Background(), "ada@example.com", "idx-1", "r")
	if err != nil || !strings.HasPrefix(red.URL, "https://idp.example/realms/clearml/protocol/saml/slo?") {
		t.Fatalf("redirect = %+v, %v", red, err)
	}
	none := newClient(t, s, func(c *sso.ProviderConfig) { withKey(c); c.IDPSLOURL = "" })
	if _, err := none.NewLogoutRequest(context.Background(), "a", "b", "c"); err == nil {
		t.Fatal("a provider without an SLO URL cannot log out")
	}
}
