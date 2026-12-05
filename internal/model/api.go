package model

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/config"
	elasticsearch "github.com/elastic/go-elasticsearch/v8"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

var (
	ErrNotFound   = errors.New("not found")
	ErrDuplicate  = errors.New("duplicate")
	ErrValidation = errors.New("validation failed")
)

type Version struct {
	Major int
	Minor int
}

func ParseVersion(value string) (Version, error) {
	value = strings.TrimSpace(strings.TrimPrefix(value, "v"))
	if value == "" {
		return Version{}, fmt.Errorf("empty API version")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 {
		return Version{}, fmt.Errorf("invalid API version %q", value)
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major < 0 {
		return Version{}, fmt.Errorf("invalid API version %q", value)
	}
	minor := 0
	if len(parts) == 2 {
		minor, err = strconv.Atoi(parts[1])
		if err != nil || minor < 0 {
			return Version{}, fmt.Errorf("invalid API version %q", value)
		}
	}
	return Version{Major: major, Minor: minor}, nil
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

func (v Version) Compare(other Version) int {
	if v.Major != other.Major {
		return v.Major - other.Major
	}
	return v.Minor - other.Minor
}

func (v Version) IsZero() bool {
	return v.Major == 0 && v.Minor == 0
}

type Identity struct {
	UserID      string
	CompanyID   string
	Role        string
	UserName    string
	CompanyName string
}

type Request struct {
	EndpointName     string
	Method           string
	Host             string
	RemoteAddr       string
	Headers          http.Header
	Data             map[string]any
	BatchedData      []map[string]any
	RawBody          []byte
	ContentType      string
	Identity         *Identity
	RequestedVersion Version
	ActualVersion    Version
}

type Response struct {
	Code        int
	Subcode     int
	Message     string
	Data        any
	ErrorData   map[string]any
	RawData     []byte
	ContentType string
	Headers     http.Header
	Cookies     []*http.Cookie
}

func OK(data any) *Response {
	return &Response{Code: http.StatusOK, Message: "OK", Data: data}
}

func Error(code, subcode int, message string, data map[string]any) *Response {
	return &Response{
		Code:      code,
		Subcode:   subcode,
		Message:   message,
		ErrorData: data,
	}
}

type Handler func(ctx context.Context, req *Request) *Response

type Endpoint struct {
	Name         string
	MinVersion   Version
	Handler      Handler
	Authorize    bool
	AllowedRoles []string
	Internal     bool
}

type Registry interface {
	Register(endpoint Endpoint) error
	Resolve(name string, requested Version) (Endpoint, bool)
	List() []Endpoint
}

type RegisterFunc func(registry Registry, deps Dependencies) error

type Registration struct {
	Register RegisterFunc
}

type Authenticator interface {
	Authenticate(ctx context.Context, headers http.Header, cookie *http.Cookie) (*Identity, error)
}

type Dependencies struct {
	Config         config.Config
	Logger         *slog.Logger
	Mongo          *mongo.Client
	AuthMongo      *mongo.Client
	Redis          *redis.Client
	WorkersRedis   *redis.Client
	Elastic        *elasticsearch.Client
	WorkersElastic *elasticsearch.Client
	Authenticator  Authenticator
	Now            Clock
}

type Clock func() time.Time
