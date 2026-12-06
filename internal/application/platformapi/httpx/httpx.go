// Package httpx holds the request/response helpers shared by the platform API handlers.
package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

// Func is a handler that returns response data or an error.
type Func func(ctx context.Context, req *model.Request) (any, error)

// Handle adapts a Func to a model.Handler: nil data becomes an empty object.
func Handle(fn Func) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		data, err := fn(ctx, req)
		if err != nil {
			return apierr.Respond(err)
		}
		if data == nil {
			data = map[string]any{}
		}
		return model.OK(data)
	}
}

// Decode copies the request data into dst, reporting a validation error on type mismatch.
func Decode(req *model.Request, dst any) error {
	data := req.Data
	if data == nil {
		data = map[string]any{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return apierr.ValidationError.New(err.Error())
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return apierr.ValidationError.New(strings.ToLower(err.Error()))
	}
	return nil
}

// Required validates that string fields are present, returning the Python "Field is required!" error.
func Required(fields map[string]string) error {
	for _, value := range fields {
		if value == "" {
			return apierr.ValidationError.New("field is required!")
		}
	}
	return nil
}

// RealIP returns the caller address like APICall.real_ip.
func RealIP(req *model.Request) string {
	if v := req.Headers.Get("X-Forwarded-For"); v != "" {
		return v
	}
	if v := req.Headers.Get("X-Real-IP"); v != "" {
		return v
	}
	if req.RemoteAddr != "" {
		if host, _, err := net.SplitHostPort(req.RemoteAddr); err == nil {
			return host
		}
		return req.RemoteAddr
	}
	return "untrackable"
}

// RequireIdentity returns the authenticated identity or a 401-style error.
func RequireIdentity(req *model.Request) (*model.Identity, error) {
	if req.Identity == nil {
		return nil, &apierr.Error{Code: http.StatusUnauthorized, Subcode: 20, Msg: "unauthorized (missing credentials)", Data: map[string]any{}}
	}
	return req.Identity, nil
}

// OptionalIdentity authenticates the request without failing when credentials are missing or invalid.
func OptionalIdentity(ctx context.Context, req *model.Request, auth model.Authenticator, cookieName string) *model.Identity {
	if req.Identity != nil {
		return req.Identity
	}
	if auth == nil {
		return nil
	}
	cookie, _ := cookieFromHeader(req.Headers, cookieName)
	identity, err := auth.Authenticate(ctx, req.Headers, cookie)
	if err != nil {
		return nil
	}
	return identity
}

func cookieFromHeader(headers http.Header, name string) (*http.Cookie, error) {
	if name == "" {
		return nil, errors.New("no cookie name")
	}
	r := http.Request{Header: http.Header{"Cookie": headers.Values("Cookie")}}
	cookie, err := r.Cookie(name)
	if err != nil {
		return nil, fmt.Errorf("cookie %s: %w", name, err)
	}
	return cookie, nil
}

// Cookie returns the named request cookie.
func Cookie(headers http.Header, name string) (*http.Cookie, error) {
	return cookieFromHeader(headers, name)
}
