// Package saml adapts github.com/russellhaering/gosaml2 to the sso.SAMLClient port.
package saml

import (
	"context"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"
	saml2 "github.com/russellhaering/gosaml2"
	"github.com/russellhaering/gosaml2/types"
	dsig "github.com/russellhaering/goxmldsig"

	"github.com/clearml/clearml-server/internal/application/sso"
)

const (
	metadataTTL        = time.Hour
	metadataRetryAfter = time.Minute
	maxMetadataBytes   = 2 << 20
	maxBodyBytes       = 1 << 20
	maxXMLTokens       = 50000
)

// Options configures one provider adapter.
type Options struct {
	Settings   sso.Settings
	Config     sso.ProviderConfig
	HTTPClient *http.Client
	Logger     *slog.Logger
	// Now is the clock; nil reads the wall clock.
	Now func() time.Time
}

type idpInfo struct {
	entityID string
	ssoURL   string
	sloURL   string
	certs    []*x509.Certificate
	fetched  time.Time
}

// Client is the SAML service provider of one identity provider.
type Client struct {
	opts   Options
	spKey  *saml2.KeyStore
	skew   time.Duration
	maxAge time.Duration

	mu sync.Mutex
	// idp and sp are rebuilt together whenever the identity provider metadata is refreshed.
	idp *idpInfo
	sp  *saml2.SAMLServiceProvider
}

var _ sso.SAMLClient = (*Client)(nil)

// New validates the key files and returns the adapter. The identity provider metadata is loaded on first use.
func New(opts Options) (*Client, error) {
	c := &Client{
		opts:   opts,
		skew:   time.Duration(*opts.Config.ClockSkewSec) * time.Second,
		maxAge: time.Duration(*opts.Config.MaxAssertionAge) * time.Second,
	}
	if opts.HTTPClient == nil {
		c.opts.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg := opts.Config; cfg.SPPrivateKeyFile != "" {
		ks, err := loadKeyStore(cfg.SPCertificateFile, cfg.SPPrivateKeyFile)
		if err != nil {
			return nil, fmt.Errorf("provider %s: %w", cfg.ID, err)
		}
		c.spKey = ks
	}
	return c, nil
}

func loadKeyStore(certFile, keyFile string) (*saml2.KeyStore, error) {
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load SP key pair: %w", err)
	}
	signer, ok := pair.PrivateKey.(crypto.Signer)
	if !ok || len(pair.Certificate) == 0 {
		return nil, errors.New("SP private key cannot sign")
	}
	return &saml2.KeyStore{Signer: signer, Cert: pair.Certificate[0]}, nil
}

func (c *Client) now() time.Time {
	if c.opts.Now != nil {
		return c.opts.Now()
	}
	return time.Now()
}

func (c *Client) logger() *slog.Logger {
	if c.opts.Logger != nil {
		return c.opts.Logger
	}
	return slog.Default()
}

// skewClock reads time through the injected clock, shifted back by the allowed skew so that the library's
// expiry checks tolerate a slow identity provider clock.
type skewClock struct {
	clockwork.Clock
	now  func() time.Time
	skew time.Duration
}

func (s skewClock) Now() time.Time                  { return s.now().Add(-s.skew) }
func (s skewClock) Since(t time.Time) time.Duration { return s.Now().Sub(t) }
func (s skewClock) Until(t time.Time) time.Duration { return t.Sub(s.Now()) }

// provider returns the library service provider, loading the identity provider metadata when needed.
func (c *Client) provider(ctx context.Context) (*saml2.SAMLServiceProvider, *idpInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sp != nil && c.now().Sub(c.idp.fetched) < metadataTTL {
		return c.sp, c.idp, nil
	}
	if err := c.reloadLocked(ctx); err != nil {
		if c.sp != nil {
			c.logger().Warn("keeping the cached identity provider metadata", "provider", c.opts.Config.ID, "error", err)
			return c.sp, c.idp, nil
		}
		return nil, nil, err
	}
	return c.sp, c.idp, nil
}

// refresh reloads the metadata after a failed validation, at most once a minute.
func (c *Client) refresh(ctx context.Context) bool {
	if c.opts.Config.IDPMetadataURL == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.idp != nil && c.now().Sub(c.idp.fetched) < metadataRetryAfter {
		return false
	}
	return c.reloadLocked(ctx) == nil
}

func (c *Client) reloadLocked(ctx context.Context) error {
	info, err := c.loadIDP(ctx)
	if err != nil {
		return err
	}
	info.fetched = c.now()
	cfg := c.opts.Config
	sp := &saml2.SAMLServiceProvider{
		IdentityProviderSSOURL:      info.ssoURL,
		IdentityProviderSSOBinding:  bindingFor(cfg.SSOBinding),
		IdentityProviderSLOURL:      info.sloURL,
		IdentityProviderSLOBinding:  saml2.BindingHttpRedirect,
		IdentityProviderIssuer:      info.entityID,
		AssertionConsumerServiceURL: c.opts.Settings.ACSURL(cfg.ID),
		ServiceProviderSLOURL:       c.opts.Settings.SLOURL(cfg.ID),
		ServiceProviderIssuer:       cfg.SPEntityID,
		AudienceURI:                 cfg.SPEntityID,
		SignAuthnRequests:           cfg.SignRequests,
		IDPCertificateStore:         &dsig.MemoryX509CertificateStore{Roots: info.certs},
		NameIdFormat:                cfg.NameIDFormat,
		Clock:                       dsig.NewFakeClock(skewClock{Clock: clockwork.NewRealClock(), now: c.now, skew: c.skew}),
		MaximumDecompressedBodySize: maxBodyBytes,
		MaximumXMLTokens:            maxXMLTokens,
	}
	if c.spKey != nil {
		if err := sp.SetSPKeyStore(c.spKey); err != nil {
			return fmt.Errorf("set SP key store: %w", err)
		}
	}
	c.idp, c.sp = info, sp
	return nil
}

func bindingFor(b string) string {
	if b == "post" {
		return saml2.BindingHttpPost
	}
	return saml2.BindingHttpRedirect
}

func (c *Client) loadIDP(ctx context.Context) (*idpInfo, error) {
	cfg := c.opts.Config
	info := &idpInfo{entityID: cfg.IDPEntityID, ssoURL: cfg.IDPSSOURL, sloURL: cfg.IDPSLOURL}
	raw, err := c.metadataSource(ctx)
	if err != nil {
		return nil, err
	}
	if raw != nil {
		md, err := parseMetadata(raw, cfg.IDPEntityID)
		if err != nil {
			return nil, err
		}
		info.entityID = firstNonEmpty(cfg.IDPEntityID, md.EntityID)
		info.ssoURL = firstNonEmpty(cfg.IDPSSOURL, serviceURL(md.IDPSSODescriptor.SingleSignOnServices, cfg.SSOBinding))
		info.sloURL = firstNonEmpty(cfg.IDPSLOURL, logoutURL(md.IDPSSODescriptor.SingleLogoutServices))
		if info.certs, err = metadataCerts(md.IDPSSODescriptor); err != nil {
			return nil, err
		}
	}
	for _, p := range cfg.IDPCertificates {
		cert, err := parsePEMCertificate(p)
		if err != nil {
			return nil, err
		}
		info.certs = append(info.certs, cert)
	}
	if info.ssoURL == "" || info.entityID == "" || len(info.certs) == 0 {
		return nil, errors.New("the identity provider metadata lacks an entity ID, SSO URL or signing certificate")
	}
	return info, nil
}

func (c *Client) metadataSource(ctx context.Context) ([]byte, error) {
	cfg := c.opts.Config
	switch {
	case cfg.IDPMetadataXML != "":
		return []byte(cfg.IDPMetadataXML), nil
	case cfg.IDPMetadataFile != "":
		raw, err := os.ReadFile(cfg.IDPMetadataFile)
		if err != nil {
			return nil, fmt.Errorf("read identity provider metadata: %w", err)
		}
		return raw, nil
	case cfg.IDPMetadataURL != "":
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.IDPMetadataURL, nil)
		if err != nil {
			return nil, fmt.Errorf("identity provider metadata URL: %w", err)
		}
		resp, err := c.opts.HTTPClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("fetch identity provider metadata: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("fetch identity provider metadata: HTTP %d", resp.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataBytes))
		if err != nil {
			return nil, fmt.Errorf("read identity provider metadata: %w", err)
		}
		return raw, nil
	}
	return nil, nil
}

type entitiesDescriptor struct {
	Entities []types.EntityDescriptor `xml:"EntityDescriptor"`
}

// parseMetadata accepts an EntityDescriptor or an EntitiesDescriptor and returns the identity provider entity.
func parseMetadata(raw []byte, wantEntityID string) (*types.EntityDescriptor, error) {
	var single types.EntityDescriptor
	if err := xml.Unmarshal(raw, &single); err == nil && single.IDPSSODescriptor != nil {
		return &single, nil
	}
	var many entitiesDescriptor
	if err := xml.Unmarshal(raw, &many); err != nil {
		return nil, fmt.Errorf("parse identity provider metadata: %w", err)
	}
	for i := range many.Entities {
		e := &many.Entities[i]
		if e.IDPSSODescriptor != nil && (wantEntityID == "" || e.EntityID == wantEntityID) {
			return e, nil
		}
	}
	return nil, errors.New("the metadata has no IDPSSODescriptor")
}

func serviceURL(services []types.SingleSignOnService, binding string) string {
	want := bindingFor(binding)
	for _, s := range services {
		if s.Binding == want {
			return s.Location
		}
	}
	if len(services) > 0 {
		return services[0].Location
	}
	return ""
}

func logoutURL(services []types.SingleLogoutService) string {
	for _, s := range services {
		if s.Binding == saml2.BindingHttpRedirect {
			return s.Location
		}
	}
	if len(services) > 0 {
		return services[0].Location
	}
	return ""
}

func metadataCerts(d *types.IDPSSODescriptor) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	for _, kd := range d.KeyDescriptors {
		if kd.Use == "encryption" {
			continue
		}
		for _, xc := range kd.KeyInfo.X509Data.X509Certificates {
			der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(xc.Data), ""))
			if err != nil {
				return nil, fmt.Errorf("decode metadata certificate: %w", err)
			}
			cert, err := x509.ParseCertificate(der)
			if err != nil {
				return nil, fmt.Errorf("parse metadata certificate: %w", err)
			}
			certs = append(certs, cert)
		}
	}
	return certs, nil
}

func parsePEMCertificate(p string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(p))
	if block == nil {
		return nil, errors.New("idp_certificates entry is not PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse idp certificate: %w", err)
	}
	return cert, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
