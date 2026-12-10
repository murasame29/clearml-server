package organization

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

const downloadKeyPrefix = "get_all_download_"

type valueMapping struct {
	key, value any
}

type fieldMapping struct {
	field   string
	name    string
	hasName bool
	values  []valueMapping
}

type prepareRequest struct {
	entityType   string
	allowPublic  bool
	searchHidden bool
	mappings     []fieldMapping
}

// parsePrepare validates a prepare_download_for_get_all request body.
func parsePrepare(data map[string]any) (prepareRequest, error) {
	var r prepareRequest
	et, present, err := OptString(data, "entity_type")
	if err != nil {
		return r, err
	}
	if present && et != "task" && et != "model" {
		return r, apierr.ValidationError.New(fmt.Sprintf("Value '%s' of field 'entity_type' is not one of task, model", et))
	}
	r.entityType = et
	if r.allowPublic, err = OptBool(data, "allow_public", true); err != nil {
		return r, err
	}
	if r.searchHidden, err = OptBool(data, "search_hidden", false); err != nil {
		return r, err
	}
	only, present, err := OptStringList(data, "only_fields")
	if err != nil {
		return r, err
	}
	if !present || len(only) < 1 {
		return r, apierr.ValidationError.New("Field 'only_fields' is required and should not be empty")
	}
	raw, ok := data["field_mappings"].([]any)
	if !ok || len(raw) < 1 {
		return r, apierr.ValidationError.New("Field 'field_mappings' is required and should not be empty")
	}
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			return r, apierr.ValidationError.New("Field 'field_mappings' items should be objects")
		}
		var fm fieldMapping
		if fm.field, err = ReqString(m, "field"); err != nil {
			return r, err
		}
		if fm.name, fm.hasName, err = OptString(m, "name"); err != nil {
			return r, err
		}
		if vals, ok := m["values"].([]any); ok {
			for _, v := range vals {
				vm, ok := v.(map[string]any)
				if !ok {
					return r, apierr.ValidationError.New("Field 'values' items should be objects")
				}
				fm.values = append(fm.values, valueMapping{key: vm["key"], value: vm["value"]})
			}
		} else if m["values"] != nil {
			return r, apierr.ValidationError.New("Field 'values' should be a list")
		}
		r.mappings = append(r.mappings, fm)
	}
	return r, nil
}

// PrepareDownloadForGetAll implements organization.prepare_download_for_get_all.
func (s *Service) PrepareDownloadForGetAll(ctx context.Context, req *model.Request, company string) (*model.Response, error) {
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	pr, err := parsePrepare(req.Data)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, fm := range pr.mappings {
		name := fm.name
		if name == "" {
			name = fm.field
		}
		if names[name] {
			return nil, apierr.ValidationError.New(fmt.Sprintf("Field_name appears more than once in field_mappings: %s", name))
		}
		names[name] = true
		keys := map[string]bool{}
		for _, v := range fm.values {
			k := canonKey(v.key)
			if keys[k] {
				return nil, apierr.ValidationError.New(fmt.Sprintf("Value key appears more than once in field_mappings: %s", pyStr(v.key)))
			}
			keys[k] = true
		}
	}
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	fetch, err := s.pageFetcher(repo, company, pr, CopyMap(req.Data), denied)
	if err != nil {
		return nil, err
	}
	if _, err := fetch(ctx, 0, 1); err != nil {
		return nil, err
	}
	if s.KV == nil {
		return nil, apierr.DataError.New("key value store is not available")
	}
	body, err := json.Marshal(req.Data)
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	id := s.NewID()
	if err := s.KV.SetEx(ctx, downloadKeyPrefix+id, s.Config.DownloadRedisTimeout, body); err != nil {
		return nil, err
	}
	return model.OK(map[string]any{"prepare_id": id}), nil
}

type pageFunc func(ctx context.Context, page, pageSize int) ([]map[string]any, error)

func (s *Service) pageFetcher(repo Repository, company string, pr prepareRequest, callData map[string]any, denied Denied) (pageFunc, error) {
	if pr.entityType != "task" && pr.entityType != "model" {
		return nil, apierr.ValidationError.New(fmt.Sprintf("Unsupported entity type: %s", pyStr(nilIfEmpty(pr.entityType))))
	}
	return func(ctx context.Context, page, pageSize int) ([]map[string]any, error) {
		params := CopyMap(callData)
		for _, k := range []string{"scroll_id", "start", "size", "refresh_scroll"} {
			delete(params, k)
		}
		params["page"] = page
		params["page_size"] = pageSize
		return repo.GetMany(ctx, pr.entityType, company, params, pr.allowPublic, denied)
	}, nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// DownloadForGetAll implements organization.download_for_get_all.
func (s *Service) DownloadForGetAll(ctx context.Context, req *model.Request, company string) (*model.Response, error) {
	repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	prepareID, err := ReqString(req.Data, "prepare_id")
	if err != nil {
		return nil, err
	}
	if s.KV == nil {
		return nil, apierr.DataError.New("key value store is not available")
	}
	raw, found, err := s.KV.Get(ctx, downloadKeyPrefix+prepareID)
	if err != nil {
		return nil, err
	}
	if !found || len(raw) == 0 {
		return nil, apierr.InvalidID.New("prepare ID not found", "prepare_id", prepareID)
	}
	var callData map[string]any
	if err := json.Unmarshal(raw, &callData); err != nil {
		return nil, apierr.DataError.New("failed parsing prepared data", "ex", err.Error())
	}
	pr, err := parsePrepare(callData)
	if err != nil {
		return nil, apierr.DataError.New("failed parsing prepared data", "ex", err.Error())
	}
	denied, err := s.denied(ctx, req)
	if err != nil {
		return nil, err
	}
	fetch, err := s.pageFetcher(repo, company, pr, callData, denied)
	if err != nil {
		return nil, err
	}
	body, err := s.generateCSV(ctx, callData, fetch)
	if err != nil {
		return nil, err
	}
	projectName, err := s.projectName(ctx, repo, callData)
	if err != nil {
		return nil, err
	}
	filename := joinNonEmpty("-", "clearml", projectName, pr.entityType+"s.csv")
	return &model.Response{
		Code:        http.StatusOK,
		Message:     "OK",
		RawData:     body,
		ContentType: "text/csv",
		Headers:     http.Header{"Content-Disposition": []string{fmt.Sprintf("attachment; filename=%q", filename)}},
	}, nil
}

func (s *Service) projectName(ctx context.Context, repo Repository, callData map[string]any) (string, error) {
	var id string
	switch t := callData["project"].(type) {
	case string:
		id = t
	case []any:
		if len(t) != 1 {
			return "", nil
		}
		first, isStr := t[0].(string)
		if t[0] == nil {
			return "root", nil
		}
		if !isStr {
			return "", nil
		}
		id = first
	}
	if id == "" {
		return "", nil
	}
	name, found, err := repo.ProjectBasename(ctx, id)
	if err != nil || !found {
		return "", err
	}
	runes := []rune(name)
	if max := s.Config.MaxProjectNameLength; max > 0 && len(runes) > max {
		runes = runes[:max]
	}
	return string(runes), nil
}

type csvColumn struct {
	name   string
	path   []string
	values map[string]any
}

func fieldPath(field string) []string {
	parts := strings.Split(field, ".")
	if len(parts) < 2 || (parts[0] != "metadata" && parts[0] != "hyperparams" && parts[0] != "configuration") {
		return parts
	}
	for i, p := range parts {
		parts[i] = unescapeKey(p)
	}
	return parts
}

var keyUnescaper = strings.NewReplacer("%2E", ".", "%24", "$", "%_%_", "__")

func unescapeKey(value string) string {
	parts := strings.Split(value, "%%")
	for i, p := range parts {
		parts[i] = keyUnescaper.Replace(p)
	}
	value = strings.Join(parts, "%")
	if strings.HasPrefix(value, "%_") {
		value = "_" + value[2:]
	}
	return value
}

func (s *Service) generateCSV(ctx context.Context, callData map[string]any, fetch pageFunc) ([]byte, error) {
	var cols []csvColumn
	for _, item := range callData["field_mappings"].([]any) {
		m := item.(map[string]any)
		field, _ := m["field"].(string)
		name := field
		if v, ok := m["name"]; ok {
			name, _ = v.(string)
		}
		values := map[string]any{}
		if vals, ok := m["values"].([]any); ok {
			for _, v := range vals {
				vm, _ := v.(map[string]any)
				values[canonKey(vm["key"])] = vm["value"]
			}
		}
		cols = append(cols, csvColumn{name: name, path: fieldPath(field), values: values})
	}
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = c.name
	}

	var buf bytes.Buffer
	page, pageSize, itemsLeft := 0, s.Config.DownloadBatchSize, s.Config.MaxDownloadItems
	for itemsLeft > 0 {
		result, err := fetch(ctx, page, min(pageSize, itemsLeft))
		if err != nil {
			return nil, err
		}
		if len(result) == 0 {
			break
		}
		itemsLeft -= len(result)
		page++
		if page == 1 {
			buf.WriteString("\ufeff")
			writeCSVRow(&buf, header, true)
		}
		for _, r := range result {
			row := make([]string, len(cols))
			for i, c := range cols {
				row[i] = sanitizeCSV(entityFieldAsString(r, c.path, c.values))
			}
			writeCSVRow(&buf, row, true)
		}
	}
	if page == 0 {
		writeCSVRow(&buf, header, false)
	}
	return buf.Bytes(), nil
}

func writeCSVRow(buf *bytes.Buffer, fields []string, quoteAll bool) {
	for i, f := range fields {
		if i > 0 {
			buf.WriteByte(',')
		}
		needQuote := quoteAll || strings.ContainsAny(f, ",\"\r\n")
		if needQuote {
			buf.WriteString(`"` + strings.ReplaceAll(f, `"`, `""`) + `"`)
		} else {
			buf.WriteString(f)
		}
	}
	buf.WriteString("\r\n")
}

func sanitizeCSV(value string) string {
	if value != "" && strings.ContainsAny(value[:1], "=+-@\t\r") {
		return "'" + value
	}
	return value
}

func entityFieldAsString(data map[string]any, path []string, values map[string]any) string {
	var node any = data
	for _, key := range path {
		m, ok := node.(map[string]any)
		if !ok || len(m) == 0 {
			node = ""
			break
		}
		next, ok := m[key]
		if !ok {
			node = ""
			break
		}
		node = next
	}
	if m, ok := node.(map[string]any); ok {
		if id, ok := m["id"]; ok {
			node = id
		} else {
			node = ""
		}
	}
	if len(values) > 0 && hashable(node) {
		if mapped, ok := values[canonKey(node)]; ok {
			node = mapped
		}
	}
	return pyStr(node)
}

func hashable(v any) bool {
	switch v.(type) {
	case []any, map[string]any:
		return false
	}
	return true
}

// canonKey makes values that compare equal in Python (1, 1.0, True) share a key.
func canonKey(v any) string {
	switch t := v.(type) {
	case nil:
		return "nil"
	case string:
		return "s:" + t
	case bool:
		if t {
			return "n:1"
		}
		return "n:0"
	}
	if f, ok := toFloat(v); ok {
		return "n:" + strconv.FormatFloat(f, 'g', -1, 64)
	}
	return fmt.Sprintf("o:%v", v)
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case int:
		return float64(t), true
	case int32:
		return float64(t), true
	case int64:
		return float64(t), true
	case float32:
		return float64(t), true
	case float64:
		return t, true
	}
	return 0, false
}

type pyStringer interface{ PyString() string }

// pyStr renders a value like Python's str().
func pyStr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case string:
		return t
	case pyStringer:
		return t.PyString()
	case []any, map[string]any:
		return pyRepr(v)
	}
	return pyRepr(v)
}

func pyRepr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case bool:
		if t {
			return "True"
		}
		return "False"
	case string:
		if strings.Contains(t, "'") && !strings.Contains(t, `"`) {
			return `"` + t + `"`
		}
		return "'" + strings.ReplaceAll(t, "'", `\'`) + "'"
	case pyStringer:
		return t.PyString()
	case int, int32, int64:
		return fmt.Sprint(t)
	case float32, float64:
		f, _ := toFloat(t)
		return pyFloat(f)
	case []any:
		items := make([]string, len(t))
		for i, x := range t {
			items[i] = pyRepr(x)
		}
		return "[" + strings.Join(items, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		items := make([]string, len(keys))
		for i, k := range keys {
			items[i] = pyRepr(k) + ": " + pyRepr(t[k])
		}
		return "{" + strings.Join(items, ", ") + "}"
	}
	return fmt.Sprint(v)
}

func pyFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	return s
}
