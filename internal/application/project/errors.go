package project

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

func mapRegexErr(err error) error {
	if errors.Is(err, domain.ErrInvalidRegex) {
		return newErr(bad, 21, "malformed regular expression")
	}
	return err
}

// apiError mirrors apierrors.BaseError message and error_data formatting.
type apiError struct {
	code, subcode int
	defaultMsg    string
	replacement   string
	extra         string
	kwargs        map[string]any
	keys          []string
}

func (e *apiError) Error() string { return e.message() }

func (e *apiError) message() string {
	msg := e.defaultMsg
	if e.replacement != "" {
		msg = e.replacement
	}
	if e.extra != "" {
		msg += " (" + e.extra + ")"
	}
	if len(e.keys) > 0 {
		parts := make([]string, 0, len(e.keys))
		for _, k := range e.keys {
			parts = append(parts, k+"="+formatKwarg(e.kwargs[k]))
		}
		msg += ": " + strings.Join(parts, ", ")
	}
	return msg
}

func (e *apiError) response() *model.Response {
	data := make(map[string]any, len(e.kwargs))
	for k, v := range e.kwargs {
		data[k] = v
	}
	return model.Error(e.code, e.subcode, e.message(), data)
}

func formatKwarg(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []string:
		return "(" + strings.Join(t, ", ") + ")"
	default:
		return fmt.Sprint(v)
	}
}

// kv builds ordered keyword arguments from alternating key/value pairs.
func kv(pairs ...any) (map[string]any, []string) {
	kwargs := make(map[string]any, len(pairs)/2)
	keys := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		k := pairs[i].(string)
		kwargs[k] = pairs[i+1]
		keys = append(keys, k)
	}
	return kwargs, keys
}

func newErr(code, subcode int, msg string, pairs ...any) *apiError {
	kwargs, keys := kv(pairs...)
	return &apiError{code: code, subcode: subcode, defaultMsg: msg, kwargs: kwargs, keys: keys}
}

func (e *apiError) withExtra(extra string) *apiError {
	cp := *e
	cp.extra = extra
	return &cp
}

func (e *apiError) withReplacement(msg string) *apiError {
	cp := *e
	cp.replacement = msg
	return &cp
}

const bad = http.StatusBadRequest

func errInvalidProjectID(id string) *apiError {
	return newErr(bad, 401, "invalid project id", "id", id)
}

func errInvalidProjectIDs(ids []string) *apiError {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	return newErr(bad, 401, "invalid project id", "ids", sorted)
}

func errValidation(msg string, pairs ...any) *apiError {
	return newErr(bad, 12, "validation error", pairs...).withExtra(msg)
}

func errMissingFields(missing []string) *apiError {
	return newErr(bad, 11, "missing required fields", "missing", missing)
}

func errFieldsValue(msg string, pairs ...any) *apiError {
	return newErr(bad, 16, "invalid value for fields", pairs...).withExtra(msg)
}

func errInvalidFields(msg string, pairs ...any) *apiError {
	return newErr(bad, 14, "fields not defined for object", pairs...).withExtra(msg)
}

func errInvalidProjectName(name string) *apiError {
	return newErr(bad, 407, "invalid project name", "name", name)
}

func errPublicProjectExists(name string) *apiError {
	return newErr(bad, 414, "Cannot create project. Public project with the same name already exists", "name", name)
}

func errPathExceedsMax(maxDepth int) *apiError {
	return newErr(bad, 409, "Project path exceed the maximum allowed depth", "max_depth", maxDepth)
}

func errExpectedUnique(company, name string) *apiError {
	return newErr(bad, 801, "value combination already exists (unique field already contains this value)",
		"name", name, "company", company).withReplacement("Project with the same name already exists")
}

func errNoWritePermission(id string) *apiError {
	return newErr(http.StatusForbidden, 21, "forbidden (modification not allowed)").
		withExtra(fmt.Sprintf("cannot modify public project(s), ids=(%s,)", quotePy(id)))
}

func quotePy(s string) string { return "'" + s + "'" }

func errInternal(err error) *apiError {
	return newErr(http.StatusInternalServerError, 0, "general server error").withExtra(err.Error())
}

// toResponse converts any error returned by a handler to an API response.
func toResponse(err error) *model.Response {
	var api *apiError
	if errors.As(err, &api) {
		return api.response()
	}
	return errInternal(err).response()
}
