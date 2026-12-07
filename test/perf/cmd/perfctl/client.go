package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"syscall"
	"time"
)

// The defaults are ClearML's published demo keys, which test/perf/compose*.yaml configure for the web user.
// Override them for any other server.
const (
	demoAccessKey = "EYVQ385RW7Y2QQUH88CZ7DWIQ1WUHP"
	demoSecretKey = "XhkH6a6ds9JBnM_MrahYyYdO-wS2bqFSm8gl-V0UZXH26Ydd6Eyi28TeBEoSr6Z3Bes"
)

// credentials are the API access/secret keys, settable by flag or PERFCTL_ACCESS_KEY / PERFCTL_SECRET_KEY.
type credentials struct{ access, secret string }

func (cr *credentials) register(fs *flag.FlagSet) {
	fs.StringVar(&cr.access, "access-key", envOr("PERFCTL_ACCESS_KEY", demoAccessKey), "API access key (env PERFCTL_ACCESS_KEY)")
	fs.StringVar(&cr.secret, "secret-key", envOr("PERFCTL_SECRET_KEY", demoSecretKey), "API secret key (env PERFCTL_SECRET_KEY)")
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// client is a minimal ClearML API client shared by seeding and load generation.
type client struct {
	base  string
	token string
	creds credentials
	http  *http.Client
}

func newClient(base string, connections int) *client {
	tr := &http.Transport{MaxIdleConns: connections, MaxIdleConnsPerHost: connections, MaxConnsPerHost: connections, IdleConnTimeout: time.Minute}
	return &client{base: base, http: &http.Client{Transport: tr, Timeout: 2 * time.Minute}}
}

type envelope struct {
	Meta struct {
		ResultCode int    `json:"result_code"`
		ResultMsg  string `json:"result_msg"`
	} `json:"meta"`
	Data json.RawMessage `json:"data"`
}

// login stores the bearer token for later calls.
func (c *client) login(ctx context.Context, cr credentials) error {
	c.creds = cr
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/auth.login", bytes.NewReader([]byte("{}")))
	if err != nil {
		return fmt.Errorf("build login request: %w", err)
	}
	req.SetBasicAuth(cr.access, cr.secret)
	req.Header.Set("Content-Type", "application/json")
	body, _, err := c.send(req)
	if err != nil {
		return err
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("decode login data: %w", err)
	}
	c.token = out.Token
	return nil
}

// call posts body to endpoint and returns the data payload and response size.
func (c *client) call(ctx context.Context, endpoint, contentType string, body []byte) (json.RawMessage, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/"+endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("build %s request: %w", endpoint, err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+c.token)
	return c.send(req)
}

func (c *client) callJSON(ctx context.Context, endpoint string, body any) (json.RawMessage, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode %s body: %w", endpoint, err)
	}
	data, _, err := c.call(ctx, endpoint, "application/json", raw)
	return data, err
}

// dialRetries covers local port exhaustion: a server that closes every connection (the Python one)
// leaves one TIME_WAIT socket per request on the load generator.
const dialRetries = 40

func (c *client) send(req *http.Request) (json.RawMessage, int, error) {
	var resp *http.Response
	var err error
	for attempt := 0; ; attempt++ {
		resp, err = c.http.Do(req)
		if err == nil || attempt >= dialRetries || !errors.Is(err, syscall.EADDRNOTAVAIL) || req.GetBody == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
		if req.Body, err = req.GetBody(); err != nil {
			return nil, 0, fmt.Errorf("%s: rewind body: %w", req.URL.Path, err)
		}
	}
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", req.URL.Path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("%s: read body: %w", req.URL.Path, err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, len(raw), fmt.Errorf("%s: HTTP %d: decode: %w", req.URL.Path, resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || env.Meta.ResultCode != http.StatusOK {
		return nil, len(raw), fmt.Errorf("%s: HTTP %d result_code %d: %s", req.URL.Path, resp.StatusCode, env.Meta.ResultCode, env.Meta.ResultMsg)
	}
	return env.Data, len(raw), nil
}
