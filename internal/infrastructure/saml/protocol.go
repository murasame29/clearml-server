package saml

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	saml2 "github.com/russellhaering/gosaml2"
	"github.com/russellhaering/gosaml2/types"
	dsigtypes "github.com/russellhaering/goxmldsig/types"

	"github.com/clearml/clearml-server/internal/application/sso"
)

func base64Std(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func invalid(err error) *sso.Failure { return &sso.Failure{Code: sso.CodeInvalidResponse, Err: err} }
func expired(err error) *sso.Failure { return &sso.Failure{Code: sso.CodeExpired, Err: err} }

// Metadata renders the SP metadata. It lists key descriptors only when an SP key pair is configured.
func (c *Client) Metadata(_ context.Context) ([]byte, error) {
	cfg := c.opts.Config
	st := c.opts.Settings
	spd := &types.SPSSODescriptor{
		AuthnRequestsSigned:        cfg.SignRequests,
		WantAssertionsSigned:       true,
		ProtocolSupportEnumeration: saml2.SAMLProtocolNamespace,
		NameIDFormats:              []string{cfg.NameIDFormat},
		AssertionConsumerServices: []types.IndexedEndpoint{{
			Binding: saml2.BindingHttpPost, Location: st.ACSURL(cfg.ID), Index: 1,
		}},
	}
	if cfg.SLOEnabled {
		spd.SingleLogoutServices = []types.Endpoint{{Binding: saml2.BindingHttpPost, Location: st.SLOURL(cfg.ID)}}
	}
	if c.spKey != nil {
		cert := dsigtypes.X509Data{X509Certificates: []dsigtypes.X509Certificate{{Data: base64Std(c.spKey.Cert)}}}
		spd.KeyDescriptors = []types.KeyDescriptor{
			{Use: "signing", KeyInfo: dsigtypes.KeyInfo{X509Data: cert}},
			{
				Use: "encryption", KeyInfo: dsigtypes.KeyInfo{X509Data: cert},
				EncryptionMethods: []types.EncryptionMethod{
					{Algorithm: types.MethodAES128GCM}, {Algorithm: types.MethodAES256GCM}, {Algorithm: types.MethodAES128CBC},
				},
			},
		}
	}
	md := &types.EntityDescriptor{
		EntityID:        cfg.SPEntityID,
		ValidUntil:      c.now().UTC().Add(7 * 24 * time.Hour),
		SPSSODescriptor: spd,
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(md); err != nil {
		return nil, fmt.Errorf("encode SP metadata: %w", err)
	}
	return buf.Bytes(), nil
}

// NewAuthnRequest builds the (optionally signed) request for the configured binding.
func (c *Client) NewAuthnRequest(ctx context.Context, relayState string) (*sso.AuthnRequest, error) {
	sp, _, err := c.provider(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := sp.BuildAuthRequestDocument()
	if err != nil {
		return nil, fmt.Errorf("build AuthnRequest: %w", err)
	}
	id := doc.Root().SelectAttrValue("ID", "")
	if id == "" {
		return nil, errors.New("the AuthnRequest has no ID")
	}
	if c.opts.Config.SSOBinding == "post" {
		body, err := sp.BuildAuthBodyPostFromDocument(relayState, doc)
		if err != nil {
			return nil, fmt.Errorf("build AuthnRequest form: %w", err)
		}
		return &sso.AuthnRequest{ID: id, Redirect: sso.Redirect{HTML: body}}, nil
	}
	target, err := sp.BuildAuthURLRedirect(relayState, doc)
	if err != nil {
		return nil, fmt.Errorf("build AuthnRequest URL: %w", err)
	}
	return &sso.AuthnRequest{ID: id, Redirect: sso.Redirect{URL: target}}, nil
}

// NewLogoutRequest builds the redirect for single logout.
func (c *Client) NewLogoutRequest(ctx context.Context, nameID, sessionIndex, relayState string) (*sso.Redirect, error) {
	sp, info, err := c.provider(ctx)
	if err != nil {
		return nil, err
	}
	if info.sloURL == "" {
		return nil, errors.New("the identity provider has no single logout URL")
	}
	build := sp.BuildLogoutRequestDocumentNoSig
	if c.opts.Config.SignRequests {
		build = sp.BuildLogoutRequestDocument
	}
	doc, err := build(nameID, sessionIndex)
	if err != nil {
		return nil, fmt.Errorf("build LogoutRequest: %w", err)
	}
	target, err := sp.BuildLogoutURLRedirect(relayState, doc)
	if err != nil {
		return nil, fmt.Errorf("build LogoutRequest URL: %w", err)
	}
	return &sso.Redirect{URL: target}, nil
}

// ParseResponse verifies a base64 SAMLResponse and returns the single assertion it carries.
func (c *Client) ParseResponse(ctx context.Context, samlResponse string) (*sso.Assertion, error) {
	sp, _, err := c.provider(ctx)
	if err != nil {
		return nil, invalid(err)
	}
	resp, err := sp.ValidateEncodedResponse(samlResponse)
	if err != nil && c.refresh(ctx) {
		// The identity provider may have rotated its signing key since the metadata was cached.
		if sp, _, perr := c.provider(ctx); perr == nil {
			resp, err = sp.ValidateEncodedResponse(samlResponse)
		}
	}
	if err != nil {
		return nil, validationFailure(err)
	}
	return c.checkResponse(resp)
}

func validationFailure(err error) *sso.Failure {
	var bad saml2.ErrInvalidValue
	if errors.As(err, &bad) && bad.Reason == saml2.ReasonExpired {
		return expired(err)
	}
	return invalid(err)
}

func parseTime(value, what string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s %q is not an RFC 3339 time", what, value)
	}
	return t, nil
}

// checkResponse applies the checks the library leaves to the caller, with the configured clock skew.
func (c *Client) checkResponse(resp *types.Response) (*sso.Assertion, error) {
	if len(resp.Assertions) != 1 {
		return nil, invalid(fmt.Errorf("expected one assertion, got %d", len(resp.Assertions)))
	}
	as := resp.Assertions[0]
	if !resp.SignatureValidated && !as.SignatureValidated {
		return nil, invalid(errors.New("neither the response nor the assertion is signed"))
	}
	now := c.now()
	if err := c.checkConditions(&as, now); err != nil {
		return nil, err
	}
	if as.IssueInstant.IsZero() {
		return nil, invalid(errors.New("the assertion has no IssueInstant"))
	}
	if as.IssueInstant.After(now.Add(c.skew)) || now.Sub(as.IssueInstant) > c.maxAge+c.skew {
		return nil, expired(fmt.Errorf("IssueInstant %s is outside the accepted window", as.IssueInstant.Format(time.RFC3339)))
	}
	if as.Subject == nil || as.Subject.NameID == nil || strings.TrimSpace(as.Subject.NameID.Value) == "" {
		return nil, invalid(errors.New("the assertion has no NameID"))
	}
	if as.Issuer == nil {
		return nil, invalid(errors.New("the assertion has no Issuer"))
	}
	inResponseTo := resp.InResponseTo
	if sc := as.Subject.SubjectConfirmation; sc != nil && sc.SubjectConfirmationData != nil && sc.SubjectConfirmationData.InResponseTo != "" {
		scd := sc.SubjectConfirmationData
		if inResponseTo != "" && inResponseTo != scd.InResponseTo {
			return nil, invalid(errors.New("InResponseTo differs between the response and the assertion"))
		}
		inResponseTo = scd.InResponseTo
	}
	out := &sso.Assertion{
		ID: as.ID, Issuer: as.Issuer.Value, InResponseTo: inResponseTo, NameID: strings.TrimSpace(as.Subject.NameID.Value),
		NameIDFormat: as.Subject.NameID.Format, Attributes: map[string][]string{},
	}
	out.NotOnOrAfter, _ = time.Parse(time.RFC3339, as.Conditions.NotOnOrAfter)
	if as.AuthnStatement != nil {
		out.SessionIndex = as.AuthnStatement.SessionIndex
	}
	if as.AttributeStatement != nil {
		for _, a := range as.AttributeStatement.Attributes {
			values := attributeValues(a)
			for _, key := range []string{a.Name, a.FriendlyName} {
				if key != "" {
					out.Attributes[key] = append(out.Attributes[key], values...)
				}
			}
		}
	}
	return out, nil
}

func attributeValues(a types.Attribute) []string {
	out := make([]string, 0, len(a.Values))
	for _, v := range a.Values {
		if v.NameID != nil {
			out = append(out, strings.TrimSpace(v.NameID.Value))
			continue
		}
		out = append(out, strings.TrimSpace(v.Value))
	}
	return out
}

func (c *Client) checkConditions(as *types.Assertion, now time.Time) error {
	cond := as.Conditions
	if cond == nil {
		return invalid(errors.New("the assertion has no Conditions"))
	}
	notBefore, err := parseTime(cond.NotBefore, "NotBefore")
	if err != nil {
		return invalid(err)
	}
	notOnOrAfter, err := parseTime(cond.NotOnOrAfter, "NotOnOrAfter")
	if err != nil {
		return invalid(err)
	}
	if now.Add(c.skew).Before(notBefore) {
		return expired(fmt.Errorf("the assertion is not valid before %s", cond.NotBefore))
	}
	if !now.Add(-c.skew).Before(notOnOrAfter) {
		return expired(fmt.Errorf("the assertion expired at %s", cond.NotOnOrAfter))
	}
	if len(cond.AudienceRestrictions) == 0 {
		return invalid(errors.New("the assertion has no AudienceRestriction"))
	}
	for _, r := range cond.AudienceRestrictions {
		matched := false
		for _, a := range r.Audiences {
			if strings.TrimSpace(a.Value) == c.opts.Config.SPEntityID {
				matched = true
			}
		}
		if !matched {
			return invalid(errors.New("the assertion is not addressed to this service provider"))
		}
	}
	return nil
}
