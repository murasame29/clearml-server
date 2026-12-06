package redisqueue

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/queue/domain"
)

func TestParseWorker(t *testing.T) {
	data := []byte(`{"key":"worker_c_u_w1","id":"w1","ip":"10.0.0.1","queues":["q1","q2"],"task":{"id":"t1","name":"task"},"register_timeout":600}`)
	w, err := parseWorker(data)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Worker{ID: "w1", IP: "10.0.0.1", Key: "worker_c_u_w1", Queues: []string{"q1", "q2"}, Task: &domain.IDName{ID: "t1", Name: "task"}}
	if !reflect.DeepEqual(w, want) {
		t.Errorf("worker = %+v", w)
	}
	idle, err := parseWorker([]byte(`{"id":"w2","queues":null}`))
	if err != nil || idle.Task != nil || len(idle.Queues) != 0 {
		t.Errorf("idle worker = %+v, %v", idle, err)
	}
	if _, err := parseWorker([]byte(`not json`)); err == nil {
		t.Error("invalid json must fail")
	}
}

func TestKeys(t *testing.T) {
	if got := WorkerKeyPattern("comp"); got != "worker_comp_*_*" {
		t.Errorf("pattern = %s", got)
	}
	if got := MetricsKey("q1"); got != "queue_metrics_q1" {
		t.Errorf("metrics key = %s", got)
	}
	if got := scrollKey("abc"); got != "<class 'apiserver.database.model.base.GetMixin.GetManyScrollState'>/abc" {
		t.Errorf("scroll key = %s", got)
	}
	if ScrollTTL != 600*time.Second {
		t.Errorf("scroll ttl = %v", ScrollTTL)
	}
}

func TestStateAndDocJSON(t *testing.T) {
	data, _ := json.Marshal(scrollState{ID: "s", Position: 3})
	if string(data) != `{"_id":"s","position":3}` {
		t.Errorf("scroll state json = %s", data)
	}
	doc, _ := json.Marshal(MetricsDoc{Timestamp: 5, Queue: "q", AvgWaitingTime: 1.5, QueueLength: 2})
	if string(doc) != `{"timestamp":5,"queue":"q","average_waiting_time":1.5,"queue_length":2}` {
		t.Errorf("metrics json = %s", doc)
	}
}
