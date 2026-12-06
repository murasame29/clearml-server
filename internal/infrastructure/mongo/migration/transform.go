package migration

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// asMap converts a decoded BSON document value to a map.
func asMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case bson.M:
		return m, true
	case map[string]any:
		return m, true
	case bson.D:
		res := make(map[string]any, len(m))
		for _, e := range m {
			res[e.Key] = e.Value
		}
		return res, true
	}
	return nil, false
}

// asList converts a decoded BSON array to a slice.
func asList(v any) ([]any, bool) {
	switch a := v.(type) {
	case bson.A:
		return a, true
	case []any:
		return a, true
	}
	return nil, false
}

// nestedGet walks a dotted path through nested documents.
func nestedGet(doc any, path ...string) (any, bool) {
	cur := doc
	for _, p := range path {
		m, ok := asMap(cur)
		if !ok {
			return nil, false
		}
		cur, ok = m[p]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func dottedGet(doc any, dotted string) (any, bool) {
	return nestedGet(doc, strings.Split(dotted, ".")...)
}

var systemTagNames = map[string][]string{
	"model":   {"active", "archived"},
	"project": {"archived", "public", "default"},
	"task":    {"active", "archived", "development"},
	"queue":   {"default"},
}

var systemTagPrefixes = map[string][]string{"task": {"annotat", "-annotat"}}

func isSystemTagName(entity, tag string) bool {
	for _, n := range systemTagNames[entity] {
		if tag == n || tag == "-"+n {
			return true
		}
	}
	return false
}

// partitionTags splits tags into user and system tags (sorted for determinism).
func partitionTags(entity string, tags, systemTags []string) (user, system []string) {
	sys := map[string]struct{}{}
	for _, t := range systemTags {
		sys[t] = struct{}{}
	}
	all := map[string]struct{}{}
	for _, t := range tags {
		all[t] = struct{}{}
		if isSystemTagName(entity, t) {
			sys[t] = struct{}{}
		}
		for _, p := range systemTagPrefixes[entity] {
			if strings.HasPrefix(strings.ToLower(t), p) {
				sys[t] = struct{}{}
			}
		}
	}
	user, system = []string{}, []string{}
	for t := range all {
		if _, ok := sys[t]; !ok {
			user = append(user, t)
		}
	}
	for t := range sys {
		system = append(system, t)
	}
	sort.Strings(user)
	sort.Strings(system)
	return user, system
}

func stringList(v any) []string {
	list, ok := asList(v)
	if !ok {
		return nil
	}
	res := make([]string, 0, len(list))
	for _, i := range list {
		if s, ok := i.(string); ok {
			res = append(res, s)
		}
	}
	return res
}

// escapeKey mirrors ParameterKeyEscaper.escape.
func escapeKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("Empty key is not allowed")
	}
	value = strings.ReplaceAll(value, "%", "%%")
	value = strings.ReplaceAll(value, ".", "%2E")
	value = strings.ReplaceAll(value, "$", "%24")
	value = strings.ReplaceAll(value, "__", "%_%_")
	if strings.HasPrefix(value, "_") {
		value = "%_" + value[1:]
	}
	return value, nil
}

// splitParamName mirrors param_utils.split_param_name. A nil default section means no sections.
func splitParamName(fullName string, defaultSection *string) (section *string, name string, err error) {
	if defaultSection == nil {
		return nil, fullName, nil
	}
	head, tail, _ := strings.Cut(fullName, "/")
	if head != "TF_DEFINE" {
		return defaultSection, fullName, nil
	}
	if tail == "" {
		return nil, "", errors.New("Parameter name cannot be empty")
	}
	return &head, tail, nil
}

// artifactID mirrors get_artifact_id: md5(key)_mode.
func artifactID(artifact map[string]any) (string, error) {
	key, ok := artifact["key"].(string)
	if !ok {
		return "", errors.New("artifact has no key")
	}
	mode, _ := artifact["mode"].(string)
	if mode == "" {
		mode = "output"
	}
	sum := md5.Sum([]byte(key))
	return hex.EncodeToString(sum[:]) + "_" + mode, nil
}

// pyStr renders a value like Python's str().
func pyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case int32:
		return strconv.Itoa(int(x))
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e16 {
			return strconv.FormatFloat(x, 'f', 1, 64)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	}
	return fmt.Sprint(v)
}

// splitDockerCmd splits "image args..." at the first space.
func splitDockerCmd(cmd string) (image, args string) {
	image, args, _ = strings.Cut(cmd, " ")
	return image, args
}

// activeDuration mirrors _get_active_duration. A nil result means unknown.
func activeDuration(now time.Time, started time.Time, completed *time.Time, running bool) *float64 {
	switch {
	case running:
		d := now.Sub(started).Seconds()
		return &d
	case completed != nil:
		d := completed.Sub(started).Seconds()
		return &d
	}
	return nil
}

func basename(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

// jsonDumps encodes decoded BSON values as JSON keeping document key order.
func jsonDumps(v any) (string, error) {
	var buf bytes.Buffer
	if err := writeJSON(&buf, v); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func writeJSON(buf *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case bson.D:
		buf.WriteByte('{')
		for i, e := range x {
			if i > 0 {
				buf.WriteString(", ")
			}
			k, _ := json.Marshal(e.Key)
			buf.Write(k)
			buf.WriteString(": ")
			if err := writeJSON(buf, e.Value); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	case bson.M, map[string]any:
		m, _ := asMap(x)
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		d := make(bson.D, len(keys))
		for i, k := range keys {
			d[i] = bson.E{Key: k, Value: m[k]}
		}
		return writeJSON(buf, d)
	case bson.A, []any:
		list, _ := asList(x)
		buf.WriteByte('[')
		for i, e := range list {
			if i > 0 {
				buf.WriteString(", ")
			}
			if err := writeJSON(buf, e); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Errorf("marshal value: %w", err)
		}
		buf.Write(b)
	}
	return nil
}
