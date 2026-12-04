package eventingest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	esevents "github.com/clearml/clearml-server/internal/infrastructure/elastic/eventingest"
	"github.com/clearml/clearml-server/internal/model"
)

const defaultWorker = "<unknown>"

// NewRegistration returns the events ingest registration wired to deps.Elastic.
// Repositories are supplied with NewRegistrationWithService when a Mongo adapter exists.
func NewRegistration() model.Registration {
	return model.Registration{Register: Register}
}

// NewRegistrationWithService registers the endpoints against a prebuilt service.
func NewRegistrationWithService(svc *Service) model.Registration {
	return model.Registration{Register: func(registry model.Registry, deps model.Dependencies) error {
		return registerService(registry, deps, svc)
	}}
}

// Register registers the events ingest endpoints.
func Register(registry model.Registry, deps model.Dependencies) error {
	svc := &Service{Now: deps.Now}
	if deps.Elastic != nil {
		svc.Store = esevents.NewStore(deps.Elastic)
	}
	return registerService(registry, deps, svc)
}

func registerService(registry model.Registry, deps model.Dependencies, svc *Service) error {
	if svc.Now == nil && deps.Now != nil {
		svc.Now = deps.Now
	}
	h := &handlers{svc: svc}
	v := func(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }
	endpoints := []model.Endpoint{
		{Name: "events.add", MinVersion: v(1, 0), Handler: h.add},
		{Name: "events.add_batch", MinVersion: v(1, 0), Handler: h.addBatch},
		{Name: "events.get_task_log", MinVersion: v(1, 5), Handler: h.getTaskLogV15},
		{Name: "events.get_task_log", MinVersion: v(1, 7), Handler: h.getTaskLogV17},
		{Name: "events.get_task_log", MinVersion: v(2, 9), Handler: h.getTaskLog},
		{Name: "events.download_task_log", MinVersion: v(1, 0), Handler: h.downloadTaskLog},
		{Name: "events.delete_for_task", MinVersion: v(1, 0), Handler: h.deleteForTask},
		{Name: "events.delete_for_model", MinVersion: v(1, 0), Handler: h.deleteForModel},
		{Name: "events.clear_task_log", MinVersion: v(1, 0), Handler: h.clearTaskLog},
		{Name: "events.clear_scroll", MinVersion: v(2, 18), Handler: h.clearScroll},
	}
	for _, ep := range endpoints {
		ep.Authorize = true
		if err := registry.Register(ep); err != nil {
			return err
		}
	}
	return nil
}

type handlers struct{ svc *Service }

func companyOf(req *model.Request) string {
	if req.Identity == nil {
		return ""
	}
	return req.Identity.CompanyID
}

func workerOf(req *model.Request) string {
	for _, name := range []string{"X-Clearml-Worker", "X-Trains-Worker"} {
		if v := req.Headers.Get(name); v != "" {
			return v
		}
	}
	return defaultWorker
}

func fail(err error) *model.Response {
	return asAPIError(err).response()
}

func (h *handlers) guard() *model.Response {
	if err := h.svc.ready(); err != nil {
		return fail(err)
	}
	return nil
}

func addResponse(res *AddResult) *model.Response {
	info := make(map[string]any, len(res.ErrorsInfo))
	for k, v := range res.ErrorsInfo {
		info[k] = v
	}
	return model.OK(map[string]any{"added": res.Added, "errors": res.Errors, "errors_info": info})
}

func (h *handlers) add(ctx context.Context, req *model.Request) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	data := make(map[string]any, len(req.Data))
	for k, v := range req.Data {
		data[k] = v
	}
	res, err := h.svc.AddEvents(ctx, companyOf(req), req.Identity, []map[string]any{data}, workerOf(req))
	if err != nil {
		return fail(err)
	}
	return addResponse(res)
}

// batchItems returns the batched events, parsing JSON lines from the raw body when needed.
func batchItems(req *model.Request) ([]map[string]any, error) {
	if len(req.BatchedData) > 0 {
		return req.BatchedData, nil
	}
	if strings.EqualFold(req.ContentType, "application/json-lines") || req.ContentType == "" {
		if len(bytes.TrimSpace(req.RawBody)) > 0 {
			return ParseJSONLines(req.RawBody)
		}
		return nil, nil
	}
	if len(req.Data) > 0 {
		return []map[string]any{req.Data}, nil
	}
	return nil, nil
}

// ParseJSONLines decodes a JSON-lines body, skipping blank lines.
func ParseJSONLines(body []byte) ([]map[string]any, error) {
	var items []map[string]any
	for n, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.UseNumber()
		var item map[string]any
		if err := dec.Decode(&item); err != nil || item == nil {
			return nil, errValidation(fmt.Sprintf("invalid JSON line %d", n+1))
		}
		items = append(items, item)
	}
	return items, nil
}

func (h *handlers) addBatch(ctx context.Context, req *model.Request) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	events, err := batchItems(req)
	if err != nil {
		return fail(err)
	}
	if len(events) == 0 {
		return errBatchNoItems().response()
	}
	res, err := h.svc.AddEvents(ctx, companyOf(req), req.Identity, events, workerOf(req))
	if err != nil {
		return fail(err)
	}
	return addResponse(res)
}

func (h *handlers) assertTask(ctx context.Context, req *model.Request, taskID string) (*Entity, error) {
	ent, err := h.svc.Repo.AssertExists(ctx, KindTask, companyOf(req), taskID, true)
	if err != nil {
		if isNotFound(err) {
			return nil, errInvalidTaskID("", map[string]any{"ids": taskID})
		}
		return nil, err
	}
	return ent, nil
}

func logResponse(events []map[string]any, total int64, scrollID *string) *model.Response {
	data := map[string]any{"events": events, "returned": len(events), "total": total}
	if scrollID != nil {
		if *scrollID == "" {
			data["scroll_id"] = nil
		} else {
			data["scroll_id"] = *scrollID
		}
	}
	return model.OK(data)
}

func (h *handlers) getTaskLogV15(ctx context.Context, req *model.Request) *model.Response {
	return h.legacyLog(ctx, req, false)
}

func (h *handlers) getTaskLogV17(ctx context.Context, req *model.Request) *model.Response {
	return h.legacyLog(ctx, req, true)
}

func (h *handlers) legacyLog(ctx context.Context, req *model.Request, withFrom bool) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	p := newParams(req.Data)
	taskID := p.str("task", true)
	batchSize := p.integer("batch_size", 500)
	order := p.enum("order", "desc", "asc", "desc")
	scrollID := p.str("scroll_id", false)
	var from string
	if withFrom {
		from = "head"
		if v, ok := req.Data["from"]; ok && truthy(v) {
			from = pyStr(v)
		}
	}
	if p.err != nil {
		return fail(p.err)
	}
	task, err := h.assertTask(ctx, req, taskID)
	if err != nil {
		return fail(err)
	}

	scrollOrder := order
	if withFrom {
		scrollOrder = "desc"
		if from == "head" {
			scrollOrder = "asc"
		}
	}
	res, err := h.svc.ScrollTaskEvents(ctx, task.IndexCompany(), taskID, scrollOrder, batchSize, scrollID)
	if err != nil {
		return fail(err)
	}
	events := res.Events
	if withFrom && scrollOrder != order {
		events = reversed(events)
	}
	return logResponse(events, res.Total, &res.ScrollID)
}

func reversed(in []map[string]any) []map[string]any {
	out := make([]map[string]any, len(in))
	for i, e := range in {
		out[len(in)-1-i] = e
	}
	return out
}

func (h *handlers) getTaskLog(ctx context.Context, req *model.Request) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	p := newParams(req.Data)
	taskID := p.str("task", true)
	batchSize := p.integer("batch_size", 5000)
	navigateEarlier := p.boolean("navigate_earlier", true)
	fromTS, hasFrom := p.optionalInt("from_timestamp")
	order := p.enum("order", "", "asc", "desc")
	metrics := p.metricVariants("metrics")
	if p.err != nil {
		return fail(p.err)
	}
	task, err := h.assertTask(ctx, req, taskID)
	if err != nil {
		return fail(err)
	}

	r := TaskLogEventsRequest{
		CompanyID: task.IndexCompany(), TaskID: taskID, BatchSize: batchSize,
		NavigateEarlier: navigateEarlier, MetricVariants: metrics,
	}
	if hasFrom {
		r.FromTimestamp = fromTS
	}
	events, total, err := h.svc.GetTaskLogEvents(ctx, r)
	if err != nil {
		return fail(err)
	}
	if order != "" && ((navigateEarlier && order == "asc") || (!navigateEarlier && order == "desc")) {
		events = reversed(events)
	}
	return logResponse(events, total, nil)
}

func (h *handlers) downloadTaskLog(ctx context.Context, req *model.Request) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	p := newParams(req.Data)
	taskID := p.str("task", true)
	if p.err != nil {
		return fail(p.err)
	}
	task, err := h.assertTask(ctx, req, taskID)
	if err != nil {
		return fail(err)
	}

	lineType := "json"
	if v, ok := req.Data["line_type"]; ok {
		lineType = strings.ToLower(pyStr(v))
	}
	lineFormat := "{asctime} {worker} {level} {msg}"
	if v, ok := req.Data["line_format"]; ok {
		lineFormat = pyStr(v)
	}

	isJSON := lineType == "json"
	var fields []formatField
	if !isJSON {
		if lineFormat == "" {
			return errMissingFields("line_format is required for plain text lines").response()
		}
		placeholders, msg := validateLineFormat(lineFormat)
		if msg != "" {
			return errFieldsValue("invalid line format", map[string]any{"error": msg}).response()
		}
		if len(placeholders) > 0 {
			return undefinedPlaceholders(placeholders).response()
		}
		lineFormat = strings.TrimRight(lineFormat, "\n") + "\n"
		fields, _ = parseFormat(lineFormat)
	}

	var out bytes.Buffer
	scrollID := ""
	const batch = 1000
	defer func() { h.svc.ClearScroll(ctx, scrollID) }()
	for {
		res, err := h.svc.ScrollTaskEvents(ctx, task.IndexCompany(), taskID, "asc", batch, scrollID)
		if err != nil {
			return fail(err)
		}
		scrollID = res.ScrollID
		if len(res.Events) == 0 {
			break
		}
		for _, ev := range res.Events {
			if ts, ok := ev["timestamp"]; ok {
				ev["asctime"] = ts
				delete(ev, "timestamp")
			}
			if isJSON {
				delete(ev, "type")
				delete(ev, "task")
				line, err := marshalLine(ev)
				if err != nil {
					return fail(errInternal(err.Error()))
				}
				out.Write(line)
				continue
			}
			line, missing := renderLine(fields, ev)
			if missing != "" {
				return undefinedPlaceholders([]string{strings.Trim(missing, "'")}).response()
			}
			out.WriteString(line)
		}
		if len(res.Events) < batch {
			break
		}
	}

	return &model.Response{
		Code:        http.StatusOK,
		Message:     "OK",
		RawData:     out.Bytes(),
		ContentType: "text/plain",
		Headers:     http.Header{"Content-Disposition": []string{fmt.Sprintf(`attachment; filename="task_%s.log"`, taskID)}},
	}
}

func undefinedPlaceholders(names []string) *apiError {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = "'" + n + "'"
	}
	e := errFieldsValue("undefined placeholders in line format", nil)
	e.kwargs = map[string]any{"placeholders": "{" + strings.Join(quoted, ", ") + "}"}
	e.keyOrder = []string{"placeholders"}
	e.kwargsMsg = map[string]string{"placeholders": "(" + strings.Join(names, ", ") + ")"}
	return e
}

func marshalLine(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (h *handlers) validateTaskForUpdate(ctx context.Context, req *model.Request, taskID string, allowLocked bool) error {
	company := companyOf(req)
	ent, err := h.svc.Repo.WritableTask(ctx, company, taskID, req.Identity)
	if err != nil {
		switch {
		case isNotFound(err):
			return errInvalidTaskID("", map[string]any{"company": company, "id": taskID})
		case isNoWrite(err):
			return errNoWritePermission(fmt.Sprintf("cannot modify public task(s), ids=('%s',)", taskID))
		}
		return err
	}
	if _, locked := lockedStatuses[ent.Status]; !allowLocked && locked {
		return errInvalidTaskID("Cannot update events for a published task", map[string]any{"company": company, "id": taskID})
	}
	return nil
}

func (h *handlers) deleteForTask(ctx context.Context, req *model.Request) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	p := newParams(req.Data)
	taskID := p.str("task", true)
	if p.err != nil {
		return fail(p.err)
	}
	if err := h.validateTaskForUpdate(ctx, req, taskID, truthy(req.Data["allow_locked"])); err != nil {
		return fail(err)
	}
	deleted, err := h.svc.DeleteTaskEvents(ctx, companyOf(req), []string{taskID})
	if err != nil {
		return fail(err)
	}
	return model.OK(map[string]any{"deleted": deleted})
}

func (h *handlers) deleteForModel(ctx context.Context, req *model.Request) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	p := newParams(req.Data)
	modelID := p.str("model", true)
	if p.err != nil {
		return fail(p.err)
	}
	company := companyOf(req)
	ent, err := h.svc.Repo.AssertExists(ctx, KindModel, company, modelID, false)
	if err != nil {
		if isNotFound(err) {
			return errInvalidModelID("", map[string]any{"ids": []string{modelID}}).response()
		}
		return fail(err)
	}
	if !truthy(req.Data["allow_locked"]) && ent.Ready {
		return errInvalidModelID("Cannot update events for a published model",
			map[string]any{"company": company, "id": modelID}).response()
	}
	deleted, err := h.svc.DeleteTaskEvents(ctx, company, []string{modelID})
	if err != nil {
		return fail(err)
	}
	return model.OK(map[string]any{"deleted": deleted})
}

func (h *handlers) clearTaskLog(ctx context.Context, req *model.Request) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	p := newParams(req.Data)
	taskID := p.str("task", true)
	threshold, _ := p.optionalInt("threshold_sec")
	allowLocked := p.boolean("allow_locked", false)
	exclude := p.strList("exclude_metrics")
	include := p.strList("include_metrics")
	if p.err != nil {
		return fail(p.err)
	}
	if err := h.validateTaskForUpdate(ctx, req, taskID, allowLocked); err != nil {
		return fail(err)
	}
	deleted, err := h.svc.ClearTaskLog(ctx, companyOf(req), taskID, ClearTaskLogParams{
		ThresholdSec: threshold, IncludeMetrics: include, ExcludeMetrics: exclude,
	})
	if err != nil {
		return fail(err)
	}
	return model.OK(map[string]any{"deleted": deleted})
}

func (h *handlers) clearScroll(ctx context.Context, req *model.Request) *model.Response {
	if r := h.guard(); r != nil {
		return r
	}
	p := newParams(req.Data)
	scrollID := p.str("scroll_id", false)
	if p.err != nil {
		return fail(p.err)
	}
	h.svc.ClearScroll(ctx, scrollID)
	return model.OK(map[string]any{})
}
