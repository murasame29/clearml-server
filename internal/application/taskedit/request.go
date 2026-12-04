package taskedit

import (
	"fmt"
	"strings"

	"github.com/clearml/clearml-server/internal/application/taskedit/domain"
	"github.com/clearml/clearml-server/internal/model"
)

// call carries the parsed context of one API request.
type call struct {
	req     *model.Request
	company string
	user    string
	version model.Version
	data    map[string]any
}

func vErr(msg string) error {
	return domain.ValidationError(strings.ToLower(msg))
}

func fieldRequired(key string) error {
	return vErr(fmt.Sprintf("field is required! (%s)", key))
}

func wrongType(key, want string) error {
	return vErr(fmt.Sprintf("value is wrong, expected type '%s' (%s)", want, key))
}

func present(data map[string]any, key string) (any, bool) {
	v, ok := data[key]
	if !ok || v == nil {
		return nil, false
	}
	return v, true
}

func reqString(data map[string]any, key string, required bool) (string, error) {
	v, ok := present(data, key)
	if !ok {
		if required {
			return "", fieldRequired(key)
		}
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", wrongType(key, "str")
	}
	return s, nil
}

func reqBool(data map[string]any, key string, def bool) (bool, error) {
	v, ok := present(data, key)
	if !ok {
		return def, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, wrongType(key, "bool")
	}
	return b, nil
}

func reqInt(data map[string]any, key string) (*int64, error) {
	v, ok := present(data, key)
	if !ok {
		return nil, nil
	}
	i, ok := toInt(v)
	if !ok {
		return nil, wrongType(key, "int")
	}
	return &i, nil
}

func reqEnum(data map[string]any, key string, required bool, def string, options ...string) (string, error) {
	s, err := reqString(data, key, required)
	if err != nil {
		return "", err
	}
	if s == "" {
		if _, ok := present(data, key); !ok {
			return def, nil
		}
	}
	if !containsString(options, s) {
		return "", vErr(fmt.Sprintf("value '%s' is not allowed, expected one of %v (%s)", s, options, key))
	}
	return s, nil
}

func reqStringList(data map[string]any, key string, minLen int) ([]string, error) {
	v, ok := present(data, key)
	if !ok {
		if minLen > 0 {
			return nil, fieldRequired(key)
		}
		return nil, nil
	}
	items, ok := asList(v)
	if !ok {
		return nil, wrongType(key, "list")
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, wrongType(key, "str")
		}
		out = append(out, s)
	}
	if len(out) < minLen {
		return nil, vErr(fmt.Sprintf("value length is lower than allowed minimum '%d' (%s)", minLen, key))
	}
	return out, nil
}

func reqMap(data map[string]any, key string, required bool) (map[string]any, error) {
	v, ok := present(data, key)
	if !ok {
		if required {
			return nil, fieldRequired(key)
		}
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, wrongType(key, "dict")
	}
	return m, nil
}

// reqItems parses a list of objects with at least minLen items.
func reqItems(data map[string]any, key string, minLen int) ([]map[string]any, error) {
	v, ok := present(data, key)
	if !ok {
		if minLen > 0 {
			return nil, fieldRequired(key)
		}
		return nil, nil
	}
	items, ok := asList(v)
	if !ok {
		return nil, wrongType(key, "list")
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, wrongType(key, "dict")
		}
		out = append(out, m)
	}
	if len(out) < minLen {
		return nil, vErr(fmt.Sprintf("value length is lower than allowed minimum '%d' (%s)", minLen, key))
	}
	return out, nil
}

// statusRequest holds the fields shared by UpdateRequest based models.
type statusRequest struct {
	task          string
	force         bool
	statusReason  string
	statusMessage string
}

func parseStatusRequest(data map[string]any) (statusRequest, error) {
	var r statusRequest
	var err error
	if r.task, err = reqString(data, "task", true); err != nil {
		return r, err
	}
	if r.force, err = reqBool(data, "force", false); err != nil {
		return r, err
	}
	if r.statusReason, err = reqString(data, "status_reason", false); err != nil {
		return r, err
	}
	r.statusMessage, err = reqString(data, "status_message", false)
	return r, err
}

// batchRequest holds ids with the shared status reason and message.
type batchRequest struct {
	ids           []string
	statusReason  string
	statusMessage string
}

func parseBatchRequest(data map[string]any) (batchRequest, error) {
	var r batchRequest
	var err error
	if r.ids, err = reqStringList(data, "ids", 1); err != nil {
		return r, err
	}
	if r.statusReason, err = reqString(data, "status_reason", false); err != nil {
		return r, err
	}
	r.statusMessage, err = reqString(data, "status_message", false)
	return r, err
}
