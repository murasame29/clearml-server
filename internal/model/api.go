package model

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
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

// Access kinds, levels and modes of an Access rule (docs/auth/rbac.md §3.2).
const (
	AccessTask         = "task"
	AccessModel        = "model"
	AccessProject      = "project"
	AccessTaskOrModel  = "task_or_model" // a model when the request sets model_events, model_metrics or model_event
	AccessProjectName  = "project_name"  // a project path; the named project or its nearest existing ancestor
	AccessParentName   = "parent_name"   // the parent path of a project path, resolved like project_name
	AccessLevelView    = "view"
	AccessLevelEdit    = "edit"
	AccessLevelManage  = "manage"
	AccessModeSingle   = ""       // any denied ID rejects the request
	AccessModeMany     = "many"   // denied IDs become per-item failures
	AccessModeFilter   = "filter" // denied IDs are dropped from the request
	AccessModeBatch    = "batch"  // the field is read from every batched item
	AccessScopeCompany = "company"
	AccessScopeAdmin   = "admin"
	AccessScopeOpen    = "open"
)

// Access is one authorization check on the IDs found at Field of the request.
// Field is a top-level name, a dotted path, or a path with "[]" to walk a list of objects.
type Access struct {
	Kind  string
	Field string
	Level string
	Mode  string
}

type Endpoint struct {
	Name         string
	MinVersion   Version
	Handler      Handler
	Authorize    bool
	AllowedRoles []string
	Internal     bool
	// Access lists the checks done before the handler when RBAC is on. Nil means none.
	Access []Access
	// Scope classifies an endpoint without Access: company (company-wide data; list filtering is in the
	// services), admin (company-wide and changed by admins only) or open (no check).
	Scope string
	// Reshapes marks endpoints that can change the project tree; the access state is rebuilt after them.
	Reshapes bool
}

// AccessGuard runs the RBAC checks of an endpoint. It returns a response to send in place of calling the
// handler, or an optional finish hook that rewrites the handler's response.
type AccessGuard interface {
	Enter(ctx context.Context, endpoint Endpoint, req *Request) (*Response, func(*Response) *Response)
}

type Registry interface {
	Register(endpoint Endpoint) error
	Resolve(name string, requested Version) (Endpoint, bool)
	List() []Endpoint
}

type RegisterFunc func(registry Registry) error

type Registration struct {
	Register RegisterFunc
}

type Authenticator interface {
	Authenticate(ctx context.Context, headers http.Header, cookie *http.Cookie) (*Identity, error)
}
