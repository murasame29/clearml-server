package organization

import (
	"context"
	"fmt"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"slices"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/clearml/clearml-server/internal/infrastructure/mongo/dialect"
)

const otherQueueID = "_other_"

// WorkloadsConfig holds services.organization.project_workloads and queue resource defaults.
type WorkloadsConfig struct {
	ExcludedTaskTags         []string
	ExcludedTaskTypes        []string
	ExcludeAppParentTasks    bool
	ExcludeTasksWithoutQueue bool
	DefaultCPUUsage          float64
	DefaultGPUUsage          float64
}

// DefaultWorkloadsConfig returns the values from config/default/services.
func DefaultWorkloadsConfig() WorkloadsConfig {
	return WorkloadsConfig{
		ExcludedTaskTags:         []string{"dataset", "reports", "hidden"},
		ExcludedTaskTypes:        []string{"dataset_import", "annotation", "annotation_manual", "report", "controller"},
		ExcludeAppParentTasks:    true,
		ExcludeTasksWithoutQueue: true,
		DefaultCPUUsage:          1.0,
		DefaultGPUUsage:          1.0,
	}
}

// WorkloadsParams are the get_project_workloads inputs.
type WorkloadsParams struct {
	Company            string
	ProjectIDs         []string
	FromDate, ToDate   string
	IncludeDevelopment bool
	BreakdownKeys      []string
	UsageFields        []string
	Now                time.Time
	// DeniedProjects are excluded from the task match.
	DeniedProjects []string
}

// ParseISODate ports ProjectWorkloads.fromisoformat (naive values are UTC).
func ParseISODate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(strings.ToUpper(s), "Z") {
		s = s[:len(s)-1]
	}
	layouts := []string{
		"2006-01-02T15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999",
		"2006-01-02T15:04-07:00", "2006-01-02T15:04", "2006-01-02-07:00", "2006-01-02",
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, apierr.ValidationError.New(fmt.Sprintf("Invalid ISO 8601 date %s", s))
}

func (c WorkloadsConfig) selectTasks(p WorkloadsParams, projectIDs []string, start, end time.Time) bson.M {
	match := bson.M{
		"company": bson.M{"$in": []string{"", p.Company}},
		"started": bson.M{"$exists": true, "$lt": end},
		"$or": bson.A{
			bson.M{"status": "in_progress"},
			bson.M{"completed": bson.M{"$gt": start}},
			bson.M{"completed": bson.M{"$exists": false}, "status_changed": bson.M{"$gt": start}},
		},
	}
	if len(projectIDs) > 0 {
		match["project"] = bson.M{"$in": projectIDs}
	}
	if len(p.DeniedProjects) > 0 {
		proj, _ := match["project"].(bson.M)
		if proj == nil {
			proj = bson.M{}
		}
		proj["$nin"] = p.DeniedProjects
		match["project"] = proj
	}
	if !p.IncludeDevelopment && c.ExcludeTasksWithoutQueue {
		match["execution.queue"] = bson.M{"$exists": true, "$nin": bson.A{nil, ""}}
	}
	var excluded []string
	if !p.IncludeDevelopment {
		excluded = append(excluded, "development")
	}
	excluded = append(excluded, c.ExcludedTaskTags...)
	if len(excluded) > 0 {
		match["system_tags"] = bson.M{"$nin": excluded}
	}
	if len(c.ExcludedTaskTypes) > 0 {
		match["type"] = bson.M{"$nin": c.ExcludedTaskTypes}
	}
	if c.ExcludeAppParentTasks {
		match["application"] = bson.M{"$eq": nil}
	}
	return bson.M{"$match": match}
}

func (c WorkloadsConfig) pipeline(p WorkloadsParams, projectIDs []string, start, end time.Time, tz string) bson.A {
	startUTC, endUTC := start.UTC(), end.UTC()
	stopMax := p.Now.UTC()
	if endUTC.Before(stopMax) {
		stopMax = endUTC
	}
	dateDiff := func(unit, from, to string) bson.M {
		return bson.M{"$dateDiff": bson.M{"startDate": from, "endDate": to, "unit": unit, "timezone": tz}}
	}
	facet := bson.M{}
	for _, f := range p.BreakdownKeys {
		keySet := bson.M{"key": "$_id.key", "date": "$_id.date"}
		keyStages := removeFields(keySet, "_id")
		facet[f+"s"] = append(bson.A{
			bson.M{"$group": bson.M{
				"_id":       bson.M{"key": "$" + f, "date": "$dates"},
				"duration":  bson.M{"$sum": "$usage.running_seconds"},
				"cpu_usage": bson.M{"$sum": "$usage.cpu_usage"},
				"gpu_usage": bson.M{"$sum": "$usage.gpu_usage"},
				"def_cpu":   bson.M{"$max": "$def_cpu"},
				"def_gpu":   bson.M{"$max": "$def_gpu"},
			}},
			bson.M{"$addFields": keySet},
		}, keyStages...)
	}
	lookupSet := bson.M{
		"cpu_usage": bson.M{"$ifNull": bson.A{bson.M{"$first": "$queues.resources.cpu_usage"}, c.DefaultCPUUsage}},
		"def_cpu": bson.M{"$cond": bson.M{
			"if": bson.M{"$lte": bson.A{bson.M{"$first": "$queues.resources.cpu_usage"}, nil}}, "then": 1, "else": 0}},
		"gpu_usage": bson.M{"$ifNull": bson.A{bson.M{"$first": "$queues.resources.gpu_usage"}, c.DefaultGPUUsage}},
		"def_gpu": bson.M{"$cond": bson.M{
			"if": bson.M{"$lte": bson.A{bson.M{"$first": "$queues.resources.gpu_usage"}, nil}}, "then": 1, "else": 0}},
		"dates": bson.M{"$map": bson.M{
			"input": bson.M{"$range": bson.A{0, bson.M{"$add": bson.A{1, dateDiff("day", "$started", "$stopped")}}}},
			"in": bson.M{"$dateTrunc": bson.M{
				"date": bson.M{"$dateAdd": bson.M{
					"startDate": "$started", "unit": "day", "amount": "$$this", "timezone": tz}},
				"unit": "day", "timezone": tz}},
		}},
	}
	lookupStages := removeFields(lookupSet, "queues")
	usageSet := bson.M{
		"usage": bson.M{"$let": bson.M{
			"vars": bson.M{"seconds": bson.M{"$subtract": bson.A{
				bson.M{"$min": bson.A{dateDiff("second", "$dates", "$stopped"), 86400}},
				bson.M{"$max": bson.A{dateDiff("second", "$dates", "$started"), 0}},
			}}},
			"in": bson.M{
				"running_seconds": "$$seconds",
				"cpu_usage":       bson.M{"$multiply": bson.A{"$$seconds", "$cpu_usage"}},
				"gpu_usage":       bson.M{"$multiply": bson.A{"$$seconds", "$gpu_usage"}},
			},
		}},
	}
	usageStages := removeFields(usageSet, "started", "stopped", "cpu_usage", "gpu_usage")
	head := bson.A{
		c.selectTasks(p, projectIDs, startUTC, endUTC),
		bson.M{"$project": bson.M{
			"_id": 0, "project": 1, "user": 1, "queue": "$execution.queue",
			"started": bson.M{"$max": bson.A{"$started", startUTC}},
			"stopped": bson.M{"$cond": bson.M{
				"if":   bson.M{"$eq": bson.A{"$status", "in_progress"}},
				"then": stopMax,
				"else": bson.M{"$min": bson.A{bson.M{"$ifNull": bson.A{"$completed", "$status_changed"}}, endUTC}},
			}},
		}},
		bson.M{"$lookup": bson.M{
			"from": "queue", "localField": "queue", "foreignField": "_id", "as": "queues",
			"pipeline": bson.A{bson.M{"$project": bson.M{"resources": 1, "_id": 0}}},
		}},
		bson.M{"$addFields": lookupSet},
	}
	head = append(head, lookupStages...)
	head = append(head, bson.M{"$unwind": bson.M{"path": "$dates"}}, bson.M{"$addFields": usageSet})
	head = append(head, usageStages...)
	return append(head, bson.M{"$facet": facet})
}

func asNumber(v any) (float64, bool, bool) {
	switch t := v.(type) {
	case int32:
		return float64(t), true, true
	case int64:
		return float64(t), true, true
	case int:
		return float64(t), true, true
	case float64:
		return t, false, true
	}
	return 0, false, false
}

// num keeps integer-ness of sums like Python does.
type num struct {
	v     float64
	isInt bool
}

func (n num) add(o num) num { return num{n.v + o.v, n.isInt && o.isInt} }

func (n num) value() any {
	if n.isInt {
		return int64(n.v)
	}
	return n.v
}

func toNum(v any) num {
	f, isInt, ok := asNumber(v)
	if !ok {
		return num{0, true}
	}
	return num{f, isInt}
}

type usageRow struct {
	key      string
	hasKey   bool
	date     time.Time
	usages   map[string]num
	defaults map[string]bool
}

func sameOrAfterDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	if ay != by {
		return ay > by
	}
	if am != bm {
		return am > bm
	}
	return ad >= bd
}

func afterDay(a, b time.Time) bool { return sameOrAfterDay(a, b) && !sameOrAfterDay(b, a) }

type keyedRows struct {
	key  string
	has  bool
	rows []usageRow
}

// buildSeries ports the per-key dates/usage accumulation of get_project_workloads_internal.
func buildSeries(rows []usageRow, start, end time.Time, loc *time.Location, usageFields []string) (dates []float64,
	perDate map[string][]any, totals map[string]any, artificial map[string]bool) {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].date.Before(rows[j].date) })
	perNum := map[string][]num{}
	total := map[string]num{}
	for _, u := range usageFields {
		total[u] = num{0, true}
		perNum[u] = nil
	}
	next := start
	appendZero := func() {
		dates = append(dates, float64(next.UnixNano())/1e9)
		next = next.Add(24 * time.Hour)
		for _, u := range usageFields {
			perNum[u] = append(perNum[u], num{0, true})
		}
	}
	for _, r := range rows {
		cur := r.date.In(loc)
		for afterDay(cur, next) {
			appendZero()
		}
		ts := float64(cur.UnixNano()) / 1e9
		if len(dates) > 0 && dates[len(dates)-1] == ts {
			for _, u := range usageFields {
				total[u] = total[u].add(r.usages[u])
				l := perNum[u]
				l[len(l)-1] = l[len(l)-1].add(r.usages[u])
			}
		} else {
			dates = append(dates, ts)
			next = cur.Add(24 * time.Hour)
			for _, u := range usageFields {
				total[u] = total[u].add(r.usages[u])
				perNum[u] = append(perNum[u], r.usages[u])
			}
		}
	}
	for sameOrAfterDay(end, next) {
		appendZero()
	}
	perDate = map[string][]any{}
	totals = map[string]any{}
	for _, u := range usageFields {
		list := make([]any, len(perNum[u]))
		for i, n := range perNum[u] {
			list[i] = n.value()
		}
		perDate[u] = list
		totals[u] = total[u].value()
	}
	artificial = map[string]bool{}
	for _, u := range usageFields {
		idx := strings.LastIndex(u, "_")
		if idx <= 0 {
			continue
		}
		t := u[:idx]
		for _, r := range rows {
			if r.defaults["def_"+t] {
				artificial[t+"_artificial_weights"] = true
				break
			}
		}
	}
	return
}

func decodeRows(raw bson.A, keyFunc func(key string, has bool) (string, bool)) []usageRow {
	var rows []usageRow
	for _, item := range raw {
		m := toMap(item)
		key, hasKey := m["key"]
		if key == nil {
			hasKey = false
		}
		var ks string
		if hasKey {
			ks, _ = key.(string)
		}
		ks, hasKey = keyFunc(ks, hasKey)
		var date time.Time
		switch d := m["date"].(type) {
		case bson.DateTime:
			date = d.Time()
		case time.Time:
			date = d
		}
		usages := map[string]num{}
		for _, u := range []string{"duration", "cpu_usage", "gpu_usage"} {
			usages[u] = toNum(m[u])
		}
		defaults := map[string]bool{}
		for _, d := range []string{"def_cpu", "def_gpu"} {
			if n := toNum(m[d]); n.v != 0 {
				defaults[d] = true
			}
		}
		rows = append(rows, usageRow{key: ks, hasKey: hasKey, date: date.UTC(), usages: usages, defaults: defaults})
	}
	return rows
}

func toMap(v any) map[string]any {
	switch t := v.(type) {
	case bson.M:
		return map[string]any(t)
	case map[string]any:
		return t
	case bson.D:
		m := make(map[string]any, len(t))
		for _, e := range t {
			m[e.Key] = e.Value
		}
		return m
	}
	return map[string]any{}
}

// ProjectWorkloads ports ProjectWorkloads.get_project_workloads.
func ProjectWorkloads(ctx context.Context, db *mongo.Database, cfg WorkloadsConfig, p WorkloadsParams) (map[string]any, error) {
	breakdown := p.BreakdownKeys
	if len(breakdown) == 0 {
		breakdown = []string{"project", "queue", "user"}
	}
	usage := p.UsageFields
	if len(usage) == 0 {
		usage = []string{"duration", "gpu_usage"}
	}
	p.BreakdownKeys, p.UsageFields = breakdown, usage
	for _, k := range breakdown {
		if k != "project" && k != "user" && k != "queue" {
			return nil, apierr.ValidationError.New("Unsupported breakdown fields", "fields", []string{k})
		}
	}
	from, err := ParseISODate(p.FromDate)
	if err != nil {
		return nil, err
	}
	to, err := ParseISODate(p.ToDate)
	if err != nil {
		return nil, err
	}
	if p.Now.IsZero() {
		p.Now = time.Now()
	}
	if from.After(to) {
		return nil, apierr.ValidationError.New("from_date cannot be later than to_date")
	}
	empty := map[string]any{}
	for _, k := range breakdown {
		empty[k+"s"] = map[string]any{"total": []any{}, "series": []any{}}
	}

	projectIDs := p.ProjectIDs
	addRoot, root := false, ""
	if len(projectIDs) == 1 {
		addRoot, root = true, projectIDs[0]
		ids, err := distinctIDs(ctx, db, "project", bson.M{"parent": root})
		if err != nil {
			return nil, err
		}
		projectIDs = ids
	}
	childToParent := map[string]string{}
	all := map[string]bool{}
	for _, id := range projectIDs {
		all[id] = true
	}
	if len(projectIDs) > 0 {
		cur, err := db.Collection("project").Find(ctx, bson.M{"path": bson.M{"$in": projectIDs}},
			optionsProjection(bson.M{"path": 1}))
		if err != nil {
			return nil, apierr.DataError.New(err.Error())
		}
		var subs []bson.M
		if err := cur.All(ctx, &subs); err != nil {
			return nil, apierr.DataError.New(err.Error())
		}
		for _, pid := range projectIDs {
			for _, s := range subs {
				id, _ := s["_id"].(string)
				if containsAny(s["path"], pid) {
					childToParent[id] = pid
					all[id] = true
				}
			}
		}
	}
	allIDs := make([]string, 0, len(all)+1)
	for id := range all {
		allIDs = append(allIDs, id)
	}
	sort.Strings(allIDs)
	if addRoot {
		allIDs = append(allIDs, root)
	}
	if len(allIDs) == 0 {
		return empty, nil
	}

	loc := from.Location()
	_, offset := from.Zone()
	tz := fmt.Sprintf("%+03d%02d", offset/3600, abs(offset%3600)/60)
	if offset < 0 && offset > -3600 {
		tz = fmt.Sprintf("-00%02d", abs(offset)/60)
	}
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	end := time.Date(to.Year(), to.Month(), to.Day(), 23, 59, 59, 999999000, loc)

	cur, err := db.Collection("task").Aggregate(ctx, cfg.pipeline(p, allIDs, start, end, tz))
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	var res []bson.M
	if err := cur.All(ctx, &res); err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	if len(res) == 0 {
		return empty, nil
	}

	allowedQueues := map[string]bool{}
	qids, err := distinctIDs(ctx, db, "queue", bson.M{"company": bson.M{"$in": []any{p.Company, "", nil}}})
	if err != nil {
		return nil, err
	}
	for _, q := range qids {
		allowedQueues[q] = true
	}

	out := map[string]any{}
	for _, field := range breakdown {
		raw, _ := res[0][field+"s"].(bson.A)
		keyFunc := func(k string, has bool) (string, bool) { return k, has }
		switch field {
		case "project":
			keyFunc = func(k string, has bool) (string, bool) {
				if parent, ok := childToParent[k]; ok && has {
					return parent, true
				}
				return k, has
			}
		case "queue":
			keyFunc = func(k string, has bool) (string, bool) {
				if !has || allowedQueues[k] {
					return k, has
				}
				return otherQueueID, true
			}
		}
		rows := decodeRows(raw, keyFunc)
		groups := map[string]*keyedRows{}
		var order []string
		for _, r := range rows {
			gk := r.key
			if !r.hasKey {
				gk = "\x00nil"
			}
			g, ok := groups[gk]
			if !ok {
				g = &keyedRows{key: r.key, has: r.hasKey}
				groups[gk] = g
				order = append(order, gk)
			}
			g.rows = append(g.rows, r)
		}
		if field == "project" {
			for _, id := range p.ProjectIDs {
				if _, ok := groups[id]; !ok {
					groups[id] = &keyedRows{key: id, has: true}
					order = append(order, id)
				}
			}
		}
		var ids []string
		for _, gk := range order {
			if groups[gk].has {
				ids = append(ids, groups[gk].key)
			}
		}
		names, err := workloadNames(ctx, db, field, ids)
		if err != nil {
			return nil, err
		}
		sort.Strings(order)
		series, total := []any{}, []any{}
		for _, gk := range order {
			g := groups[gk]
			if len(g.rows) == 0 {
				continue
			}
			var name, id any
			if g.has {
				id = g.key
				name = g.key
				if n, ok := names[g.key]; ok {
					name = n
				}
			}
			dates, perDate, totals, artificial := buildSeries(g.rows, start, end, loc, usage)
			ds := make([]any, len(dates))
			for i, d := range dates {
				ds[i] = d
			}
			s := map[string]any{"name": name, "id": id, "dates": ds}
			t := map[string]any{"name": name, "id": id}
			for _, u := range usage {
				s[u] = perDate[u]
				t[u] = totals[u]
			}
			for k := range artificial {
				s[k], t[k] = true, true
			}
			series, total = append(series, s), append(total, t)
		}
		out[field+"s"] = map[string]any{"total": total, "series": series}
	}
	return out, nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func containsAny(list any, s string) bool {
	switch t := list.(type) {
	case bson.A:
		for _, x := range t {
			if x == s {
				return true
			}
		}
	case []string:
		if slices.Contains(t, s) {
			return true
		}
	}
	return false
}

func workloadNames(ctx context.Context, db *mongo.Database, field string, ids []string) (map[string]string, error) {
	names := map[string]string{}
	if field == "queue" {
		names[otherQueueID] = "other"
	}
	if len(ids) == 0 {
		return names, nil
	}
	coll := map[string]string{"project": "project", "user": "user", "queue": "queue"}[field]
	cur, err := db.Collection(coll).Find(ctx, bson.M{"_id": bson.M{"$in": ids}},
		optionsProjection(bson.M{"name": 1, "display_name": 1}))
	if err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	var docs []bson.M
	if err := cur.All(ctx, &docs); err != nil {
		return nil, apierr.DataError.New(err.Error())
	}
	for _, d := range docs {
		id, _ := d["_id"].(string)
		name, _ := d["name"].(string)
		if dn, _ := d["display_name"].(string); field == "queue" && dn != "" {
			name = dn
		}
		names[id] = name
	}
	return names, nil
}

// removeFields drops fields with $$REMOVE inside set, or with a trailing exclusion $project on DocumentDB, which lacks $$REMOVE.
func removeFields(set bson.M, fields ...string) bson.A {
	if !dialect.DocumentDB() {
		for _, f := range fields {
			set[f] = "$$REMOVE"
		}
		return nil
	}
	exclude := bson.M{}
	for _, f := range fields {
		exclude[f] = 0
	}
	return bson.A{bson.M{"$project": exclude}}
}
