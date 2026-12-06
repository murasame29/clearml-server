// Package docdbproxy stands in for the DocumentDB MONGODB-AWS login in tests.
// It speaks the server side of the SASL conversation, has the signed GetCallerIdentity request
// verified by an STS mock, and only then relays the connection to a plain mongod.
// Authorization is limited to a role allow-list; DocumentDB's $external users are not modelled.
package docdbproxy

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	opMsg        = 2013
	maxFrameSize = 48 << 20
	// maxDateSkew is the window within which STS accepts a signed request.
	maxDateSkew = 15 * time.Minute
)

// Server is a MONGODB-AWS verifying proxy in front of a mongod.
type Server struct {
	// Backend is the host:port of the mongod that receives authenticated traffic.
	Backend string
	// STSURL is the base URL of the STS mock that receives the client-signed GetCallerIdentity request.
	STSURL string
	// STSHost is announced to the client and signed by it; a regional host selects the signing region.
	STSHost string
	// AllowedRoleARNs lists the IAM role (or user) ARNs that may log in.
	AllowedRoleARNs []string
	// TLS is the server certificate; nil serves plain TCP.
	TLS *tls.Config
	// Now overrides the clock in tests.
	Now func() time.Time
	// HTTPClient calls the STS mock.
	HTTPClient *http.Client
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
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

type session struct {
	s      *Server
	client net.Conn
	mu     sync.Mutex // serializes writes to the client
	authed bool
	nonce  []byte
	server []byte
}

func (s *Server) handle(client net.Conn) {
	defer func() { _ = client.Close() }()
	backend, err := net.DialTimeout("tcp", s.Backend, 5*time.Second)
	if err != nil {
		log.Printf("docdbproxy: dial backend: %v", err)
		return
	}
	defer func() { _ = backend.Close() }()
	sess := &session{s: s, client: client}
	go func() {
		_, _ = io.Copy(&lockedWriter{sess}, backend)
		_ = client.Close()
	}()
	for {
		frame, err := readFrame(client)
		if err != nil {
			return
		}
		forward, reply := sess.inspect(frame)
		if reply != nil {
			if err := sess.write(reply); err != nil {
				return
			}
		}
		if forward {
			if _, err := backend.Write(frame); err != nil {
				return
			}
		}
	}
}

type lockedWriter struct{ s *session }

func (w *lockedWriter) Write(p []byte) (int, error) {
	if err := w.s.write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *session) write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.client.Write(p)
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(hdr[:])
	if n < 16 || n > maxFrameSize {
		return nil, fmt.Errorf("bad frame length %d", n)
	}
	frame := make([]byte, n)
	copy(frame, hdr[:])
	if _, err := io.ReadFull(r, frame[4:]); err != nil {
		return nil, err
	}
	return frame, nil
}

// inspect decides what to do with one client frame: relay it, answer it, or both are false/nil to drop it.
func (s *session) inspect(frame []byte) (forward bool, reply []byte) {
	if s.authed {
		return true, nil
	}
	opcode := binary.LittleEndian.Uint32(frame[12:16])
	if opcode != opMsg {
		// Only the legacy OP_QUERY handshake can precede authentication; anything else is dropped below.
		return opcode == 2004, nil
	}
	reqID := binary.LittleEndian.Uint32(frame[4:8])
	doc, err := commandDoc(frame)
	if err != nil {
		return false, errorReply(reqID, 2, "BadValue", err.Error())
	}
	name := ""
	if e, err := doc.Elements(); err == nil && len(e) > 0 {
		name = e[0].Key()
	}
	switch strings.ToLower(name) {
	case "hello", "ismaster":
		return true, nil
	case "saslstart":
		return false, s.saslStart(reqID, doc)
	case "saslcontinue":
		return false, s.saslContinue(reqID, doc)
	}
	return false, errorReply(reqID, 13, "Unauthorized", "command "+name+" requires authentication")
}

func commandDoc(frame []byte) (bson.Raw, error) {
	if len(frame) < 16+4+1+5 || frame[20] != 0 {
		return nil, errors.New("unsupported OP_MSG layout")
	}
	n := int(binary.LittleEndian.Uint32(frame[21:25]))
	if n < 5 || 21+n > len(frame) {
		return nil, errors.New("bad command document")
	}
	return bson.Raw(frame[21 : 21+n]), nil
}

func (s *session) saslStart(reqID uint32, doc bson.Raw) []byte {
	if m, _ := doc.Lookup("mechanism").StringValueOK(); m != "MONGODB-AWS" {
		return errorReply(reqID, 334, "MechanismUnavailable", "only MONGODB-AWS is accepted")
	}
	_, payload, ok := doc.Lookup("payload").BinaryOK()
	if !ok {
		return errorReply(reqID, 2, "BadValue", "missing payload")
	}
	var first struct {
		R bson.Binary `bson:"r"`
		P int32       `bson:"p"`
	}
	if err := bson.Unmarshal(payload, &first); err != nil || len(first.R.Data) != 32 {
		return errorReply(reqID, 18, "AuthenticationFailed", "malformed client first message")
	}
	s.nonce = first.R.Data
	s.server = append(append([]byte{}, first.R.Data...), randomBytes(32)...)
	msg, _ := bson.Marshal(bson.D{{Key: "s", Value: bson.Binary{Data: s.server}}, {Key: "h", Value: s.s.STSHost}})
	return okReply(reqID, false, msg)
}

func (s *session) saslContinue(reqID uint32, doc bson.Raw) []byte {
	if s.server == nil {
		return errorReply(reqID, 18, "AuthenticationFailed", "no conversation")
	}
	_, payload, _ := doc.Lookup("payload").BinaryOK()
	var final struct {
		A string `bson:"a"`
		D string `bson:"d"`
		T string `bson:"t"`
	}
	if err := bson.Unmarshal(payload, &final); err != nil {
		return errorReply(reqID, 18, "AuthenticationFailed", "malformed client final message")
	}
	if payload == nil || final.A == "" {
		// The client's trailing empty saslContinue after done=true.
		return okReply(reqID, true, nil)
	}
	arn, err := s.s.verify(context.Background(), final.A, final.D, final.T, s.server)
	if err != nil {
		log.Printf("docdbproxy: login rejected: %v", err)
		return errorReply(reqID, 18, "AuthenticationFailed", "Authentication failed.")
	}
	log.Printf("docdbproxy: login accepted for %s", arn)
	s.authed = true
	return okReply(reqID, true, nil)
}

var signedHeadersRe = regexp.MustCompile(`SignedHeaders=([^,\s]+)`)

// verify has the STS mock authenticate the client-signed request and returns the matching IAM ARN.
func (s *Server) verify(ctx context.Context, authorization, date, token string, serverNonce []byte) (string, error) {
	signed := signedHeadersRe.FindStringSubmatch(authorization)
	if signed == nil {
		return "", errors.New("no SignedHeaders")
	}
	have := map[string]bool{}
	for h := range strings.SplitSeq(signed[1], ";") {
		have[h] = true
	}
	for _, h := range []string{"host", "x-amz-date", "x-mongodb-server-nonce"} {
		if !have[h] {
			return "", fmt.Errorf("header %s is not signed", h)
		}
	}
	signedAt, err := time.Parse("20060102T150405Z", date)
	if err != nil {
		return "", fmt.Errorf("bad date: %w", err)
	}
	if d := s.now().Sub(signedAt); d > maxDateSkew || d < -maxDateSkew {
		return "", fmt.Errorf("request signed at %s is outside the %s window", signedAt, maxDateSkew)
	}
	body := "Action=GetCallerIdentity&Version=2011-06-15"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(s.STSURL, "/")+"/", strings.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build sts request: %w", err)
	}
	req.Host = s.STSHost
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Amz-Date", date)
	req.Header.Set("X-MongoDB-Server-Nonce", base64.StdEncoding.EncodeToString(serverNonce))
	req.Header.Set("X-MongoDB-GS2-CB-Flag", "n")
	req.Header.Set("Authorization", authorization)
	if token != "" {
		req.Header.Set("X-Amz-Security-Token", token)
	}
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("call sts: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("sts rejected the request: %s %s", resp.Status, bytes.TrimSpace(raw))
	}
	var out struct {
		Arn string `xml:"GetCallerIdentityResult>Arn"`
	}
	if err := xml.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("parse sts response: %w", err)
	}
	if out.Arn == "" {
		return "", errors.New("sts response has no Arn")
	}
	principal := principalARN(out.Arn)
	if slices.Contains(s.AllowedRoleARNs, principal) {
		return principal, nil
	}
	return "", fmt.Errorf("principal %s is not allowed", principal)
}

var assumedRoleRe = regexp.MustCompile(`^arn:aws:sts::(\d+):assumed-role/([^/]+)/.+$`)

// principalARN maps an assumed-role ARN to the IAM role ARN that a DocumentDB $external user is named after.
func principalARN(arn string) string {
	if m := assumedRoleRe.FindStringSubmatch(arn); m != nil {
		return "arn:aws:iam::" + m[1] + ":role/" + m[2]
	}
	return arn
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func reply(respTo uint32, doc []byte) []byte {
	out := make([]byte, 0, 16+5+len(doc))
	out = binary.LittleEndian.AppendUint32(out, uint32(16+4+1+len(doc)))
	out = binary.LittleEndian.AppendUint32(out, binary.LittleEndian.Uint32(randomBytes(4)))
	out = binary.LittleEndian.AppendUint32(out, respTo)
	out = binary.LittleEndian.AppendUint32(out, opMsg)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = append(out, 0)
	return append(out, doc...)
}

func okReply(respTo uint32, done bool, payload []byte) []byte {
	doc, _ := bson.Marshal(bson.D{
		{Key: "conversationId", Value: int32(1)}, {Key: "done", Value: done},
		{Key: "payload", Value: bson.Binary{Data: payload}}, {Key: "ok", Value: 1.0},
	})
	return reply(respTo, doc)
}

func errorReply(respTo uint32, code int32, codeName, msg string) []byte {
	doc, _ := bson.Marshal(bson.D{
		{Key: "ok", Value: 0.0}, {Key: "errmsg", Value: msg}, {Key: "code", Value: code}, {Key: "codeName", Value: codeName},
	})
	return reply(respTo, doc)
}
