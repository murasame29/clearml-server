package eventingest

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

const (
	emptyScroll      = "FFFF"
	scrollKeepAlive  = "1h"
	maxScrollSize    = 10000
	bulkChunkSize    = 500
	eventTypeLog     = "log"
	eventTypeScalar  = "training_stats_scalar"
	eventTypePlot    = "plot"
	invalidIterError = "Iteration number should not exceed 9223372036854775807"
)

var eventTypes = map[string]struct{}{
	"training_stats_scalar": {}, "training_stats_vector": {}, "training_debug_image": {},
	"plot": {}, "log": {},
}

var eventIDFields = []string{"task", "iter", "metric", "variant", "key"}

var lockedStatuses = map[string]struct{}{"publishing": {}, "published": {}}

// Service implements the events write and task-log read paths.
type Service struct {
	Store EventStore
	Repo  Repository
	Now   func() time.Time
	// SkipIterationMetrics lists metrics that do not advance last_iteration.
	SkipIterationMetrics map[string]struct{}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) ready() error {
	if s.Store == nil || s.Repo == nil {
		return errInternal("events service is not configured")
	}
	return nil
}

func indexName(companyID, eventType string) string {
	eventType = strings.ReplaceAll(strings.ToLower(eventType), " ", "_")
	return "events-" + eventType + "-" + strings.ToLower(companyID)
}

func newDocID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// pyStr renders a decoded JSON value the way Python str() would.
func pyStr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case string:
		return t
	case bool:
		if t {
			return "True"
		}
		return "False"
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e16 {
			return strconv.FormatFloat(t, 'f', -1, 64)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

func eventID(event map[string]any) string {
	var parts []string
	for _, f := range eventIDFields {
		if v, ok := event[f]; ok {
			parts = append(parts, pyStr(v))
		}
	}
	sum := md5.Sum([]byte(strings.Join(parts, "-")))
	return hex.EncodeToString(sum[:])
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	}
	return true
}

// toInt64 converts a decoded JSON value to int64; ok is false on range overflow or bad type.
func toInt64(v any) (int64, bool) {
	switch t := v.(type) {
	case int:
		return int64(t), true
	case int64:
		return t, true
	case float64:
		if math.IsNaN(t) || t >= 9.223372036854775807e18 || t < -9.223372036854775808e18 {
			return 0, false
		}
		return int64(t), true
	case bool:
		if t {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n, err == nil
	case interface{ String() string }:
		n, err := strconv.ParseInt(t.String(), 10, 64)
		if err != nil {
			f, _, ferr := big.ParseFloat(t.String(), 10, 64, big.ToNearestEven)
			if ferr != nil {
				return 0, false
			}
			bi, _ := f.Int(nil)
			if !bi.IsInt64() {
				return 0, false
			}
			return bi.Int64(), true
		}
		return n, true
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case interface{ Float64() (float64, error) }:
		f, err := t.Float64()
		return f, err == nil
	}
	return 0, false
}

func hashName(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// AddResult is the events.add / events.add_batch payload.
type AddResult struct {
	Added      int
	Errors     int
	ErrorsInfo map[string]int
}

// AddEvents ports EventBLL.add_events.
func (s *Service) AddEvents(ctx context.Context, companyID string, identity *model.Identity, events []map[string]any, worker string) (*AddResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	userID := ""
	if identity != nil {
		userID = identity.UserID
	}

	taskIDs := map[string]bool{}
	modelIDs := map[string]bool{}
	for _, event := range events {
		var entityIDs map[string]bool
		if truthy(event["model_event"]) {
			if m, ok := event["model"]; ok {
				delete(event, "model")
				if m != nil {
					event["task"] = m
				}
			}
			entityIDs = modelIDs
		} else {
			event["model_event"] = false
			entityIDs = taskIDs
		}

		id, _ := event["task"].(string)
		allowLocked := truthy(event["allow_locked"])
		delete(event, "allow_locked")
		if id == "" {
			continue
		}
		if prev, ok := entityIDs[id]; !ok {
			entityIDs[id] = allowLocked
		} else if prev != allowLocked {
			return nil, errValidation("Inconsistent allow_locked setting in the passed events for " + id)
		}
	}

	var both []string
	for id := range taskIDs {
		if _, ok := modelIDs[id]; ok {
			both = append(both, id)
		}
	}
	if len(both) > 0 {
		return nil, apierr.ValidationError.New("Inconsistent model_event setting in the passed events", "tasks", both)
	}

	validModels, err := s.Repo.WritableIDs(ctx, KindModel, companyID, identity, modelIDs)
	if err != nil {
		return nil, err
	}
	validTasks, err := s.Repo.WritableIDs(ctx, KindTask, companyID, identity, taskIDs)
	if err != nil {
		return nil, err
	}

	var (
		actions        []IndexAction
		usedTasks      = map[string]struct{}{}
		usedModels     = map[string]struct{}{}
		taskIter       = map[string]int64{}
		lastScalar     = map[string]map[string]map[string]map[string]any{}
		lastEvents     = map[string]map[string]map[string]map[string]any{}
		errorsPerType  = map[string]int{}
		plotActions    []map[string]any
		invalidIterCnt int
	)

	for _, event := range events {
		xAxisLabel, hasLabel := event["x_axis_label"]
		delete(event, "x_axis_label")

		rawType, ok := event["type"]
		if !ok || rawType == nil {
			errorsPerType["Event must have a 'type' field"]++
			continue
		}
		eventType := strings.ReplaceAll(pyStr(rawType), " ", "_")
		if _, ok := eventTypes[eventType]; !ok {
			errorsPerType["Invalid event type "+eventType]++
			continue
		}

		modelEvent := truthy(event["model_event"])
		if modelEvent && eventType == eventTypeLog {
			errorsPerType["Task log events are not supported for models"]++
			continue
		}

		rawID, has := event["task"]
		if !has || rawID == nil {
			errorsPerType["Event must have a 'task' field"]++
			continue
		}
		entityID := pyStr(rawID)
		valid := validTasks
		kind := "task"
		if modelEvent {
			valid, kind = validModels, "model"
		}
		if _, ok := valid[entityID]; !ok {
			errorsPerType["Invalid "+kind+" id "+entityID]++
			continue
		}

		event["type"] = eventType
		if ts, ok := event["ts"]; ok {
			delete(event, "ts")
			event["timestamp"] = ts
		}
		if _, ok := event["timestamp"]; !ok {
			event["timestamp"] = s.now().UnixMilli()
		}
		if _, ok := event["worker"]; !ok {
			event["worker"] = worker
		}

		var iter int64
		hasIter := false
		if raw, ok := event["iter"]; ok && raw != nil {
			n, ok := toInt64(raw)
			if !ok {
				errorsPerType[invalidIterError]++
				invalidIterCnt++
				continue
			}
			iter, hasIter = n, true
			event["iter"] = n
		}

		if v, ok := event["values"]; ok {
			event["value"] = v
			delete(event, "values")
		}
		if m, _ := event["metric"].(string); m == "" {
			event["metric"] = ""
		}
		if v, _ := event["variant"].(string); v == "" {
			event["variant"] = ""
		}

		action := IndexAction{Index: indexName(companyID, eventType), Source: event}
		if eventType != eventTypeLog {
			action.ID = eventID(event)
		} else {
			action.ID = newDocID()
		}

		metric, _ := event["metric"].(string)
		if _, skip := s.SkipIterationMetrics[metric]; hasIter && !skip {
			if cur, ok := taskIter[entityID]; !ok || iter > cur {
				taskIter[entityID] = iter
			}
		}

		if modelEvent {
			usedModels[entityID] = struct{}{}
		} else {
			usedTasks[entityID] = struct{}{}
			updateLastEvents(lastEvents, entityID, event)
		}
		if eventType == eventTypeScalar {
			updateLastScalar(lastScalar, entityID, event, xAxisLabel, hasLabel)
		}
		if eventType == eventTypePlot {
			plotActions = append(plotActions, event)
		}
		actions = append(actions, action)
	}
	for _, ev := range plotActions {
		preparePlot(ev)
	}

	added := 0
	for start := 0; start < len(actions); start += bulkChunkSize {
		end := min(start+bulkChunkSize, len(actions))
		ok, failed, err := s.Store.BulkIndex(ctx, actions[start:end])
		if err != nil {
			return nil, errDataError(err.Error())
		}
		added += ok
		if failed > 0 {
			errorsPerType["Error when indexing events batch"] += failed
		}
	}

	for id := range usedModels {
		if err := s.updateStats(ctx, KindModel, companyID, userID, id, taskIter, lastScalar, nil); err != nil {
			return nil, err
		}
	}
	var remaining []string
	for id := range usedTasks {
		updated, err := s.updateStatsResult(ctx, KindTask, companyID, userID, id, taskIter, lastScalar, lastEvents)
		if err != nil {
			return nil, err
		}
		if !updated {
			remaining = append(remaining, id)
		}
	}
	if len(remaining) > 0 {
		if err := s.Repo.SetLastUpdate(ctx, companyID, userID, remaining); err != nil {
			return nil, err
		}
	}

	if invalidIterCnt > 0 {
		return nil, errDataError(fmt.Sprintf("%d document(s) failed to index.", invalidIterCnt))
	}
	if added == 0 {
		return nil, errEventsNotAdded(errorsPerType)
	}
	total := 0
	for _, n := range errorsPerType {
		total += n
	}
	return &AddResult{Added: added, Errors: total, ErrorsInfo: errorsPerType}, nil
}

func (s *Service) updateStats(ctx context.Context, kind EntityKind, companyID, userID, id string,
	iters map[string]int64, scalars map[string]map[string]map[string]map[string]any, events map[string]map[string]map[string]map[string]any) error {
	_, err := s.updateStatsResult(ctx, kind, companyID, userID, id, iters, scalars, events)
	return err
}

func (s *Service) updateStatsResult(ctx context.Context, kind EntityKind, companyID, userID, id string,
	iters map[string]int64, scalars map[string]map[string]map[string]map[string]any, events map[string]map[string]map[string]map[string]any) (bool, error) {
	upd := StatisticsUpdate{EntityID: id}
	if n, ok := iters[id]; ok {
		upd.IterMax = &n
	}
	if m, ok := scalars[id]; ok {
		upd.LastScalarEvents = m
	}
	if m, ok := events[id]; ok {
		upd.LastEvents = m
	}
	// Python skips the task update when nothing was aggregated.
	if kind == KindTask && upd.IterMax == nil && len(upd.LastEvents) == 0 && len(upd.LastScalarEvents) == 0 {
		return false, nil
	}
	return s.Repo.UpdateStatistics(ctx, kind, companyID, userID, upd)
}

func updateLastEvents(all map[string]map[string]map[string]map[string]any, entityID string, event map[string]any) {
	eventType, _ := event["type"].(string)
	if eventType == "" {
		return
	}
	metric, _ := event["metric"].(string)
	byMetric := all[entityID]
	if byMetric == nil {
		byMetric = map[string]map[string]map[string]any{}
		all[entityID] = byMetric
	}
	byType := byMetric[metric]
	if byType == nil {
		byType = map[string]map[string]any{}
		byMetric[metric] = byType
	}
	prev, ok := byType[eventType]
	if ok {
		pts, _ := toFloat(prev["timestamp"])
		nts, _ := toFloat(event["timestamp"])
		if pts >= nts {
			return
		}
	}
	byType[eventType] = event
}

func updateLastScalar(all map[string]map[string]map[string]map[string]any, entityID string, event map[string]any, label any, hasLabel bool) {
	value, ok := toFloat(event["value"])
	if !ok {
		return
	}
	metric, _ := event["metric"].(string)
	variant, _ := event["variant"].(string)
	mh, vh := hashName(metric), hashName(variant)

	byMetric := all[entityID]
	if byMetric == nil {
		byMetric = map[string]map[string]map[string]any{}
		all[entityID] = byMetric
	}
	byVariant := byMetric[mh]
	if byVariant == nil {
		byVariant = map[string]map[string]any{}
		byMetric[mh] = byVariant
	}
	last := byVariant[vh]
	if last == nil {
		last = map[string]any{}
		byVariant[vh] = last
	}

	last["metric"] = metric
	last["variant"] = variant
	count, _ := last["count"].(int64)
	last["count"] = count + 1
	total, _ := last["total"].(float64)
	last["total"] = total + value

	evIter, _ := toInt64(event["iter"])
	evTS, _ := toFloat(event["timestamp"])
	lastIter, hasLastIter := last["iter"].(int64)
	lastTS, hasLastTS := last["timestamp"].(float64)
	if !hasLastIter {
		lastIter = evIter
	}
	if !hasLastTS {
		lastTS = evTS
	}
	if evIter > lastIter || (evIter == lastIter && evTS >= lastTS) {
		last["value"] = value
		last["iter"] = evIter
		last["timestamp"] = evTS
		if hasLabel && label != nil {
			last["x_axis_label"] = label
		}
	}

	if fi, ok := last["first_value_iter"].(int64); !ok || evIter < fi {
		last["first_value"] = value
		last["first_value_iter"] = evIter
	}
	if mn, ok := last["min_value"].(float64); !ok || value < mn {
		last["min_value"] = value
		last["min_value_iter"] = evIter
	}
	if mx, ok := last["max_value"].(float64); !ok || value > mx {
		last["max_value"] = value
		last["max_value_iter"] = evIter
	}
}

func (s *Service) indexExists(ctx context.Context, companyID, eventType string) (bool, error) {
	ok, err := s.Store.IndexExists(ctx, indexName(companyID, eventType))
	if err != nil {
		return false, errDataError(err.Error())
	}
	return ok, nil
}

// ScrollResult is the legacy scroll-based read result.
type ScrollResult struct {
	Events   []map[string]any
	ScrollID string
	Total    int64
}

func hitsToEvents(hits []Hit) []map[string]any {
	events := make([]map[string]any, 0, len(hits))
	for _, h := range hits {
		events = append(events, h.Source)
	}
	return events
}

// ScrollTaskEvents ports EventBLL.scroll_task_events for task logs.
func (s *Service) ScrollTaskEvents(ctx context.Context, companyID, taskID, order string, batchSize int, scrollID string) (*ScrollResult, error) {
	if scrollID == emptyScroll {
		return &ScrollResult{Events: []map[string]any{}, ScrollID: scrollID}, nil
	}
	var (
		res *SearchResult
		err error
	)
	if scrollID != "" {
		res, err = s.Store.Scroll(ctx, scrollID, scrollKeepAlive)
	} else {
		exists, eerr := s.indexExists(ctx, companyID, eventTypeLog)
		if eerr != nil {
			return nil, eerr
		}
		if !exists {
			return &ScrollResult{Events: []map[string]any{}}, nil
		}
		body := map[string]any{
			"size":  min(batchSize, maxScrollSize),
			"sort":  map[string]any{"timestamp": map[string]any{"order": order}},
			"query": map[string]any{"bool": map[string]any{"must": []any{map[string]any{"term": map[string]any{"task": taskID}}}}},
		}
		res, err = s.Store.Search(ctx, indexName(companyID, eventTypeLog), body, scrollKeepAlive)
	}
	if err != nil {
		return nil, errDataError(err.Error())
	}

	out := &ScrollResult{Events: hitsToEvents(res.Hits), Total: res.Total, ScrollID: res.ScrollID}
	if res.ScrollID != "" && len(res.Hits) == 0 {
		s.ClearScroll(ctx, res.ScrollID)
		out.ScrollID = emptyScroll
	}
	return out, nil
}

// ClearScroll releases a scroll context; failures are not surfaced to the caller.
func (s *Service) ClearScroll(ctx context.Context, scrollID string) {
	if scrollID == "" || scrollID == emptyScroll || s.Store == nil {
		return
	}
	_ = s.Store.ClearScroll(ctx, scrollID)
}

// TaskLogEventsRequest drives the v2.9 timestamp-paged log read.
type TaskLogEventsRequest struct {
	CompanyID        string
	TaskID           string
	BatchSize        int
	NavigateEarlier  bool
	FromTimestamp    any
	MetricVariants   map[string][]string
	MetricVariantsOK bool
	OnlyFields       []string
	SkipTotal        bool
}

func metricVariantsCondition(mv map[string][]string) map[string]any {
	var conds []any
	for metric, variants := range mv {
		if len(variants) > 0 {
			conds = append(conds, map[string]any{"bool": map[string]any{"must": []any{
				map[string]any{"term": map[string]any{"metric": metric}},
				map[string]any{"terms": map[string]any{"variant": variants}},
			}}})
		} else {
			conds = append(conds, map[string]any{"term": map[string]any{"metric": metric}})
		}
	}
	return map[string]any{"bool": map[string]any{"should": conds}}
}

// GetTaskLogEvents ports EventsIterator.get_task_events for task logs.
func (s *Service) GetTaskLogEvents(ctx context.Context, r TaskLogEventsRequest) ([]map[string]any, int64, error) {
	exists, err := s.indexExists(ctx, r.CompanyID, eventTypeLog)
	if err != nil {
		return nil, 0, err
	}
	if !exists {
		return []map[string]any{}, 0, nil
	}

	must := []any{map[string]any{"terms": map[string]any{"task": []string{r.TaskID}}}}
	query := any(must[0])
	if len(r.MetricVariants) > 0 {
		must = append(must, metricVariantsCondition(r.MetricVariants))
		query = map[string]any{"bool": map[string]any{"must": must}}
	}

	dir := "asc"
	if r.NavigateEarlier {
		dir = "desc"
	}
	body := map[string]any{"size": r.BatchSize, "query": query, "sort": map[string]any{"timestamp": dir}}
	if r.SkipTotal {
		body["track_total_hits"] = false
	}
	fields := r.OnlyFields
	if len(fields) > 0 {
		if !slices.Contains(fields, "timestamp") {
			fields = append(slices.Clone(fields), "timestamp")
		}
		body["_source"] = fields
	}
	if truthy(r.FromTimestamp) {
		body["search_after"] = []any{r.FromTimestamp}
	}

	index := indexName(r.CompanyID, eventTypeLog)
	res, err := s.Store.Search(ctx, index, body, "")
	if err != nil {
		return nil, 0, errDataError(err.Error())
	}
	if len(res.Hits) == 0 {
		return []map[string]any{}, res.Total, nil
	}
	events := hitsToEvents(res.Hits)

	// Fetch the remaining events sharing the last timestamp so pages do not drop them.
	last := events[len(events)-1]["timestamp"]
	body2 := map[string]any{
		"size":             maxScrollSize,
		"track_total_hits": false,
		"query": map[string]any{"bool": map[string]any{
			"must": append(append([]any{}, must...), map[string]any{"term": map[string]any{"timestamp": last}}),
		}},
	}
	if len(fields) > 0 {
		body2["_source"] = fields
	}
	res2, err := s.Store.Search(ctx, index, body2, "")
	if err != nil {
		return nil, 0, errDataError(err.Error())
	}
	if len(res2.Hits) < 2 {
		return events, res.Total, nil
	}
	seen := make(map[string]struct{}, len(res.Hits))
	for _, h := range res.Hits {
		seen[h.ID] = struct{}{}
	}
	for _, h := range res2.Hits {
		if _, ok := seen[h.ID]; !ok {
			events = append(events, h.Source)
		}
	}
	return events, res.Total, nil
}

// DeleteTaskEvents ports EventBLL.delete_task_events with wait_for_delete=True.
func (s *Service) DeleteTaskEvents(ctx context.Context, companyID string, ids []string) (int64, error) {
	var deleted int64
	for start := 0; start < len(ids); start += 100 {
		chunk := ids[start:min(start+100, len(ids))]
		body := map[string]any{"query": map[string]any{"terms": map[string]any{"task": chunk}}}
		n, err := s.Store.DeleteByQuery(ctx, indexName(companyID, "*"), body, true)
		if err != nil {
			return 0, errDataError(err.Error())
		}
		deleted += n
	}
	return deleted, nil
}

// ClearTaskLogParams are the optional filters of events.clear_task_log.
type ClearTaskLogParams struct {
	ThresholdSec   int64
	IncludeMetrics []string
	ExcludeMetrics []string
}

// ClearTaskLog ports EventBLL.clear_task_log.
func (s *Service) ClearTaskLog(ctx context.Context, companyID, taskID string, p ClearTaskLogParams) (int64, error) {
	exists, err := s.indexExists(ctx, companyID, eventTypeLog)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, nil
	}
	must := []any{map[string]any{"term": map[string]any{"task": taskID}}}
	if p.ThresholdSec != 0 {
		cutoff := s.now().UnixMilli() - p.ThresholdSec*1000
		must = append(must, map[string]any{"range": map[string]any{"timestamp": map[string]any{"lt": cutoff}}})
	}
	if len(p.IncludeMetrics) > 0 {
		must = append(must, map[string]any{"terms": map[string]any{"metric": p.IncludeMetrics}})
	}
	boolQ := map[string]any{"must": must}
	if len(p.ExcludeMetrics) > 0 {
		boolQ["must_not"] = []any{map[string]any{"terms": map[string]any{"metric": p.ExcludeMetrics}}}
	}
	n, err := s.Store.DeleteByQuery(ctx, indexName(companyID, eventTypeLog), map[string]any{"query": map[string]any{"bool": boolQ}}, true)
	if err != nil {
		return 0, errDataError(err.Error())
	}
	return n, nil
}

// asAPIError converts repository and store errors to API errors.
func asAPIError(err error) *apiError {
	if ae, ok := errors.AsType[*apiError](err); ok {
		return ae
	}
	return errInternal(err.Error())
}

const plotCompressionThreshold = 100_000

var imgSourceRegex = regexp.MustCompile(`(?i)['"]source['"]:\s?['"]([a-z][a-z0-9+\-.]*://.*?)['"]`)

// preparePlot sets plot_len and source_urls and compresses large plots as the Python server does.
func preparePlot(event map[string]any) {
	delete(event, "plot_data") // generated server-side only; a client value would be inflated on read
	plot, _ := event["plot_str"].(string)
	if plot == "" {
		event["plot_len"] = 0
		return
	}
	n := len([]rune(plot))
	event["plot_len"] = n

	var urls []string
	seen := map[string]struct{}{}
	for _, m := range imgSourceRegex.FindAllStringSubmatch(plot, -1) {
		if _, ok := seen[m[1]]; !ok {
			seen[m[1]] = struct{}{}
			urls = append(urls, m[1])
		}
	}
	if len(urls) > 0 {
		event["source_urls"] = urls
	}

	if n >= plotCompressionThreshold {
		var buf bytes.Buffer
		w, _ := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
		_, _ = w.Write([]byte(plot))
		_ = w.Close()
		event["plot_data"] = encodeBase64Lines(buf.Bytes())
		delete(event, "plot_str")
	}
}

// encodeBase64Lines mimics Python base64.encodebytes (76-char lines, trailing newline).
func encodeBase64Lines(b []byte) string {
	enc := base64.StdEncoding.EncodeToString(b)
	var sb strings.Builder
	for len(enc) > 76 {
		sb.WriteString(enc[:76])
		sb.WriteByte('\n')
		enc = enc[76:]
	}
	sb.WriteString(enc)
	sb.WriteByte('\n')
	return sb.String()
}

func isNotFound(err error) bool { return errors.Is(err, model.ErrNotFound) }

func isNoWrite(err error) bool { return errors.Is(err, ErrNoWritePermission) }
