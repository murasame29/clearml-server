package tasklifecycle

import (
	"fmt"
	"time"
)

type updateRequest struct {
	Task          string
	Force         bool
	StatusReason  string
	StatusMessage string
}

type stopRequest struct {
	updateRequest
	IncludePipelineSteps bool
}

type enqueueRequest struct {
	updateRequest
	Queue                string
	QueueName            string
	VerifyWatchedQueue   bool
	UpdateExecutionQueue bool
}

type dequeueRequest struct {
	updateRequest
	RemoveFromAllQueues bool
	NewStatus           string
}

type resetRequest struct {
	updateRequest
	ClearAll                bool
	ReturnFileURLs          bool
	DeleteOutputModels      bool
	DeleteExternalArtifacts bool
}

type completedRequest struct {
	updateRequest
	Publish bool
}

type batchBase struct {
	IDs           []string
	StatusReason  string
	StatusMessage string
}

type stopManyRequest struct {
	batchBase
	Force                bool
	IncludePipelineSteps bool
}

type enqueueManyRequest struct {
	batchBase
	Queue              string
	QueueName          string
	ValidateTasks      bool
	VerifyWatchedQueue bool
}

type dequeueManyRequest struct {
	batchBase
	RemoveFromAllQueues bool
	NewStatus           string
}

type resetManyRequest struct {
	batchBase
	Force                   bool
	ClearAll                bool
	ReturnFileURLs          bool
	DeleteOutputModels      bool
	DeleteExternalArtifacts bool
}

// args reads typed fields from a request body and keeps the first error.
type args struct {
	data map[string]any
	err  error
}

func (a *args) fail(key, msg string) {
	if a.err == nil {
		a.err = errValidation(msg, "field", key)
	}
}

func (a *args) value(key string) (any, bool) {
	v, ok := a.data[key]
	if !ok || v == nil {
		return nil, false
	}
	return v, true
}

func (a *args) str(key string, required bool) string {
	v, ok := a.value(key)
	if !ok {
		if required {
			a.fail(key, "Field is required!")
		}
		return ""
	}
	s, isStr := v.(string)
	if !isStr {
		a.fail(key, fmt.Sprintf("Field '%s' must be a string", key))
		return ""
	}
	return s
}

func (a *args) boolean(key string, def bool) bool {
	v, ok := a.value(key)
	if !ok {
		return def
	}
	b, isBool := v.(bool)
	if !isBool {
		a.fail(key, fmt.Sprintf("Field '%s' must be a boolean", key))
		return def
	}
	return b
}

func (a *args) strList(key string, minItems int) []string {
	v, ok := a.value(key)
	if !ok {
		if minItems > 0 {
			a.fail(key, "Field is required!")
		}
		return nil
	}
	items, isList := v.([]any)
	if !isList {
		if strs, isStrs := v.([]string); isStrs {
			items = make([]any, len(strs))
			for i, s := range strs {
				items[i] = s
			}
		} else {
			a.fail(key, fmt.Sprintf("Field '%s' must be a list of strings", key))
			return nil
		}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, isStr := item.(string)
		if !isStr {
			a.fail(key, fmt.Sprintf("Field '%s' must be a list of strings", key))
			return nil
		}
		out = append(out, s)
	}
	if len(out) < minItems {
		a.fail(key, fmt.Sprintf("Number of items in '%s' must be at least %d", key, minItems))
	}
	return out
}

func (a *args) update() updateRequest {
	return updateRequest{
		Task:          a.str("task", true),
		Force:         a.boolean("force", false),
		StatusReason:  a.str("status_reason", false),
		StatusMessage: a.str("status_message", false),
	}
}

func (a *args) batch() batchBase {
	return batchBase{
		IDs:           a.strList("ids", 1),
		StatusReason:  a.str("status_reason", false),
		StatusMessage: a.str("status_message", false),
	}
}

func parseUpdate(data map[string]any) (updateRequest, error) {
	a := &args{data: data}
	r := a.update()
	return r, a.err
}

func parseStop(data map[string]any) (stopRequest, error) {
	a := &args{data: data}
	r := stopRequest{updateRequest: a.update(), IncludePipelineSteps: a.boolean("include_pipeline_steps", false)}
	return r, a.err
}

func parseEnqueue(data map[string]any) (enqueueRequest, error) {
	a := &args{data: data}
	r := enqueueRequest{
		updateRequest:        a.update(),
		Queue:                a.str("queue", false),
		QueueName:            a.str("queue_name", false),
		VerifyWatchedQueue:   a.boolean("verify_watched_queue", false),
		UpdateExecutionQueue: a.boolean("update_execution_queue", true),
	}
	return r, a.err
}

func parseDequeue(data map[string]any) (dequeueRequest, error) {
	a := &args{data: data}
	r := dequeueRequest{
		updateRequest:       a.update(),
		RemoveFromAllQueues: a.boolean("remove_from_all_queues", false),
		NewStatus:           a.str("new_status", false),
	}
	return r, a.err
}

func parseReset(data map[string]any) (resetRequest, error) {
	a := &args{data: data}
	r := resetRequest{
		updateRequest:           a.update(),
		ClearAll:                a.boolean("clear_all", false),
		ReturnFileURLs:          a.boolean("return_file_urls", false),
		DeleteOutputModels:      a.boolean("delete_output_models", true),
		DeleteExternalArtifacts: a.boolean("delete_external_artifacts", true),
	}
	return r, a.err
}

func parseCompleted(data map[string]any) (completedRequest, error) {
	a := &args{data: data}
	r := completedRequest{updateRequest: a.update(), Publish: a.boolean("publish", false)}
	return r, a.err
}

func parsePing(data map[string]any) (string, error) {
	a := &args{data: data}
	task := a.str("task", true)
	return task, a.err
}

func parseStopMany(data map[string]any) (stopManyRequest, error) {
	a := &args{data: data}
	r := stopManyRequest{
		batchBase:            a.batch(),
		Force:                a.boolean("force", false),
		IncludePipelineSteps: a.boolean("include_pipeline_steps", false),
	}
	return r, a.err
}

func parseEnqueueMany(data map[string]any) (enqueueManyRequest, error) {
	a := &args{data: data}
	r := enqueueManyRequest{
		batchBase:          a.batch(),
		Queue:              a.str("queue", false),
		QueueName:          a.str("queue_name", false),
		ValidateTasks:      a.boolean("validate_tasks", false),
		VerifyWatchedQueue: a.boolean("verify_watched_queue", false),
	}
	return r, a.err
}

func parseDequeueMany(data map[string]any) (dequeueManyRequest, error) {
	a := &args{data: data}
	r := dequeueManyRequest{
		batchBase:           a.batch(),
		RemoveFromAllQueues: a.boolean("remove_from_all_queues", false),
		NewStatus:           a.str("new_status", false),
	}
	return r, a.err
}

func parseResetMany(data map[string]any) (resetManyRequest, error) {
	a := &args{data: data}
	r := resetManyRequest{
		batchBase:               a.batch(),
		Force:                   a.boolean("force", false),
		ClearAll:                a.boolean("clear_all", false),
		ReturnFileURLs:          a.boolean("return_file_urls", false),
		DeleteOutputModels:      a.boolean("delete_output_models", true),
		DeleteExternalArtifacts: a.boolean("delete_external_artifacts", true),
	}
	return r, a.err
}

// isoTime renders times like the Python API (ISO 8601 with a +00:00 offset).
type isoTime time.Time

func (t isoTime) MarshalJSON() ([]byte, error) {
	u := time.Time(t).UTC()
	layout := "2006-01-02T15:04:05.000000"
	if u.Nanosecond()/1000 == 0 {
		layout = "2006-01-02T15:04:05"
	}
	return []byte(`"` + u.Format(layout) + `+00:00"`), nil
}

func renderFields(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for k, v := range fields {
		switch t := v.(type) {
		case time.Time:
			out[k] = isoTime(t)
		case *time.Time:
			if t == nil {
				out[k] = nil
			} else {
				out[k] = isoTime(*t)
			}
		default:
			out[k] = v
		}
	}
	return out
}

func updateBody(res *statusResult) map[string]any {
	fields := res.Fields
	if fields == nil {
		fields = map[string]any{}
	}
	return map[string]any{"updated": res.Updated, "fields": renderFields(fields)}
}
