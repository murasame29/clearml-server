// Package valkeyproxy stands in for ElastiCache IAM authentication in tests.
// It terminates TLS, answers AUTH and HELLO by verifying the SigV4 presigned token the client sends as
// the password, and relays everything after that to a plain Valkey. It also reproduces the documented limits:
// tokens last 15 minutes, a connection is dropped after MaxConnAge unless AUTH/HELLO renews it, and
// re-authentication is refused inside MULTI/EXEC.
package valkeyproxy

import (
	"bufio"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearml/clearml-server/test/awsmock/mockkit"
)

const (
	tokenTTL  = 15 * time.Minute
	clockSkew = 5 * time.Minute
)

// Server is an ElastiCache-IAM verifying proxy in front of a Valkey.
type Server struct {
	Backend    string
	TLS        *tls.Config
	Secrets    mockkit.SecretLookup
	CacheNames []string // lower-case replication group IDs or serverless cache names
	User       string
	Region     string
	Serverless bool
	// MaxConnAge is the time after which an IAM connection is dropped; 12h on AWS.
	MaxConnAge time.Duration
	Now        func() time.Time
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) maxAge() time.Duration {
	if s.MaxConnAge > 0 {
		return s.MaxConnAge
	}
	return 12 * time.Hour
}

// Serve accepts connections on l until it is closed.
func (s *Server) Serve(l net.Listener) error {
	if s.TLS != nil {
		l = tls.NewListener(l, s.TLS)
	}
	for {
		c, err := l.Accept()
		if err != nil {
			return fmt.Errorf("accept: %w", err)
		}
		go s.handle(c)
	}
}

type conn struct {
	s       *Server
	client  net.Conn
	mu      sync.Mutex
	authed  bool
	inMulti bool
	cutoff  *time.Timer
}

func (s *Server) handle(client net.Conn) {
	defer func() { _ = client.Close() }()
	backend, err := net.DialTimeout("tcp", s.Backend, 5*time.Second)
	if err != nil {
		log.Printf("valkeyproxy: dial backend: %v", err)
		return
	}
	defer func() { _ = backend.Close() }()
	c := &conn{s: s, client: client}
	defer func() {
		if c.cutoff != nil {
			c.cutoff.Stop()
		}
	}()
	go func() {
		_, _ = io.Copy(c, backend)
		_ = client.Close()
	}()
	r := bufio.NewReader(client)
	for {
		args, raw, err := readCommand(r)
		if err != nil {
			return
		}
		if err := c.dispatch(args, raw, backend); err != nil {
			return
		}
	}
}

func (c *conn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.client.Write(p)
}

func (c *conn) reply(s string) error {
	_, err := c.Write([]byte(s))
	return err
}

func (c *conn) dispatch(args []string, raw []byte, backend net.Conn) error {
	name := strings.ToUpper(args[0])
	switch name {
	case "AUTH", "HELLO":
		return c.authenticate(name, args, backend)
	}
	if !c.authed {
		return c.reply("-NOAUTH Authentication required.\r\n")
	}
	switch name {
	case "MULTI":
		c.inMulti = true
	case "EXEC", "DISCARD":
		c.inMulti = false
	}
	_, err := backend.Write(raw)
	return err
}

func (c *conn) authenticate(name string, args []string, backend net.Conn) error {
	if c.inMulti {
		return c.reply("-ERR re-authentication is not supported inside MULTI/EXEC\r\n")
	}
	var user, token, hello string
	switch name {
	case "AUTH":
		switch len(args) {
		case 2:
			user, token = c.s.User, args[1]
		case 3:
			user, token = args[1], args[2]
		default:
			return c.reply("-ERR wrong number of arguments for 'auth' command\r\n")
		}
	case "HELLO":
		hello = "HELLO"
		if len(args) > 1 {
			hello = "HELLO " + args[1]
		}
		for i := 2; i+2 < len(args); i++ {
			if strings.EqualFold(args[i], "AUTH") {
				user, token = args[i+1], args[i+2]
				break
			}
		}
		if token == "" {
			return c.reply("-NOAUTH HELLO must authenticate with an IAM token\r\n")
		}
	}
	if err := c.s.check(user, token); err != nil {
		log.Printf("valkeyproxy: auth rejected: %v", err)
		return c.reply("-WRONGPASS invalid username-password pair or user is disabled.\r\n")
	}
	c.authed = true
	c.armCutoff()
	// Forwarding a command keeps the reply in order with pipelined traffic.
	command := hello
	if name == "AUTH" {
		command = "CLIENT SETNAME awsmock"
	}
	_, err := backend.Write(encode(strings.Fields(command)))
	return err
}

func (c *conn) armCutoff() {
	if c.cutoff != nil {
		c.cutoff.Stop()
	}
	c.cutoff = time.AfterFunc(c.s.maxAge(), func() { _ = c.client.Close() })
}

// check verifies the IAM token against the rules ElastiCache applies.
func (s *Server) check(user, token string) error {
	p, err := mockkit.ParsePresigned(token)
	if err != nil {
		return err
	}
	switch {
	case user != s.User || p.User != s.User:
		return fmt.Errorf("user %q/%q is not the IAM user", user, p.User)
	case p.Service != "elasticache" || p.Region != s.Region:
		return fmt.Errorf("scope %s/%s does not match elasticache/%s", p.Service, p.Region, s.Region)
	case p.SignedHeaders != "host":
		return fmt.Errorf("signed headers %q", p.SignedHeaders)
	case p.Serverless != s.Serverless:
		return errors.New("cache type mismatch")
	case p.Expires <= 0 || p.Expires > tokenTTL:
		return fmt.Errorf("expires %s is outside (0, %s]", p.Expires, tokenTTL)
	}
	known := false
	for _, n := range s.CacheNames {
		known = known || n == p.Host
	}
	if !known {
		return fmt.Errorf("cache %q is not served here (names must be lower case)", p.Host)
	}
	now := s.now()
	if now.Before(p.Date.Add(-clockSkew)) || now.After(p.Date.Add(p.Expires)) {
		return fmt.Errorf("token signed at %s expired or not yet valid at %s", p.Date, now)
	}
	secret, err := s.Secrets(context.Background(), p.AccessKeyID)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(p.SignatureFor(secret)), []byte(p.Signature)) != 1 {
		return errors.New("signature does not match")
	}
	return nil
}

// readCommand reads one RESP array of bulk strings and returns its parts and raw bytes.
func readCommand(r *bufio.Reader) ([]string, []byte, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, nil, err
	}
	raw := []byte(line)
	if !strings.HasPrefix(line, "*") {
		return nil, nil, fmt.Errorf("unsupported inline command %q", line)
	}
	n, err := strconv.Atoi(strings.TrimSpace(line[1:]))
	if err != nil || n < 1 || n > 1024 {
		return nil, nil, fmt.Errorf("bad array header %q", line)
	}
	args := make([]string, 0, n)
	for range n {
		hdr, err := r.ReadString('\n')
		if err != nil {
			return nil, nil, err
		}
		size, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(hdr, "$")))
		if err != nil || !strings.HasPrefix(hdr, "$") || size < 0 || size > 512<<20 {
			return nil, nil, fmt.Errorf("bad bulk header %q", hdr)
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, nil, err
		}
		raw = append(append(raw, hdr...), buf...)
		args = append(args, string(buf[:size]))
	}
	return args, raw, nil
}

func encode(args []string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	return []byte(b.String())
}
