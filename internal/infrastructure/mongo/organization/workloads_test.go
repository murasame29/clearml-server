package organization

import (
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestParseISODate(t *testing.T) {
	got, err := ParseISODate("2024-05-06T01:02:03+09:00")
	if err != nil {
		t.Fatal(err)
	}
	if _, off := got.Zone(); off != 9*3600 {
		t.Fatalf("offset = %d", off)
	}
	got, err = ParseISODate("2024-05-06T01:02:03Z")
	if err != nil || got.UTC().Hour() != 1 {
		t.Fatalf("Z suffix: %v %v", got, err)
	}
	if _, err := ParseISODate("2024-05-06"); err != nil {
		t.Fatalf("date only: %v", err)
	}
	if _, err := ParseISODate("yesterday"); err == nil {
		t.Fatal("expected error")
	}
}

func TestBuildSeries(t *testing.T) {
	loc := time.FixedZone("x", 0)
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, loc)
	end := time.Date(2024, 1, 4, 23, 59, 59, 0, loc)
	rows := []usageRow{
		{date: time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC), usages: map[string]num{"duration": {100, true}, "gpu_usage": {50.5, false}},
			defaults: map[string]bool{"def_gpu": true}},
		{date: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), usages: map[string]num{"duration": {10, true}, "gpu_usage": {1, false}}},
	}
	dates, per, totals, artificial := buildSeries(rows, start, end, loc, []string{"duration", "gpu_usage"})
	if len(dates) != 4 {
		t.Fatalf("expected 4 days, got %d: %v", len(dates), dates)
	}
	wantDur := []any{int64(0), int64(10), int64(100), int64(0)}
	if !reflect.DeepEqual(per["duration"], wantDur) {
		t.Fatalf("duration = %#v", per["duration"])
	}
	if totals["duration"] != int64(110) || totals["gpu_usage"] != 51.5 {
		t.Fatalf("totals = %#v", totals)
	}
	if !artificial["gpu_artificial_weights"] || artificial["cpu_artificial_weights"] {
		t.Fatalf("artificial = %v", artificial)
	}
	if dates[0] != float64(start.Unix()) {
		t.Fatalf("first date = %v", dates[0])
	}
}

func TestBuildSeriesMergesSameDate(t *testing.T) {
	loc := time.UTC
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, loc)
	end := time.Date(2024, 1, 1, 23, 59, 59, 0, loc)
	d := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []usageRow{
		{date: d, usages: map[string]num{"duration": {5, true}}},
		{date: d, usages: map[string]num{"duration": {7, true}}},
	}
	_, per, totals, _ := buildSeries(rows, start, end, loc, []string{"duration"})
	if !reflect.DeepEqual(per["duration"], []any{int64(12)}) || totals["duration"] != int64(12) {
		t.Fatalf("per=%v totals=%v", per, totals)
	}
}

func TestDecodeRowsKeyMapping(t *testing.T) {
	raw := bson.A{
		bson.M{"key": "child", "date": bson.NewDateTimeFromTime(time.Unix(0, 0)), "duration": int64(3), "def_cpu": int32(1)},
		bson.M{"key": nil, "date": bson.NewDateTimeFromTime(time.Unix(0, 0)), "duration": int64(4)},
	}
	rows := decodeRows(raw, func(k string, has bool) (string, bool) {
		if k == "child" {
			return "parent", true
		}
		return k, has
	})
	if rows[0].key != "parent" || !rows[0].hasKey || !rows[0].defaults["def_cpu"] {
		t.Fatalf("row0 = %+v", rows[0])
	}
	if rows[1].hasKey {
		t.Fatalf("null key must have no key: %+v", rows[1])
	}
	if rows[0].usages["duration"].value() != int64(3) {
		t.Fatalf("usage = %+v", rows[0].usages)
	}
}

func TestSelectTasksPipeline(t *testing.T) {
	cfg := DefaultWorkloadsConfig()
	match := cfg.selectTasks(WorkloadsParams{Company: "co"}, []string{"p"}, time.Unix(0, 0), time.Unix(10, 0))["$match"].(bson.M)
	if !reflect.DeepEqual(match["system_tags"], bson.M{"$nin": []string{"development", "dataset", "reports", "hidden"}}) {
		t.Fatalf("system_tags = %#v", match["system_tags"])
	}
	if _, ok := match["execution.queue"]; !ok {
		t.Fatal("tasks without queue must be excluded by default")
	}
	match = cfg.selectTasks(WorkloadsParams{Company: "co", IncludeDevelopment: true}, nil, time.Unix(0, 0), time.Unix(10, 0))["$match"].(bson.M)
	if _, ok := match["execution.queue"]; ok {
		t.Fatal("development mode must keep tasks without queue")
	}
	if _, ok := match["project"]; ok {
		t.Fatal("no project filter expected for empty ids")
	}
}
