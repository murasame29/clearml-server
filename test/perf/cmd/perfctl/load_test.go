package main

import (
	"context"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// envelopeServer answers every request with the given HTTP status and ClearML-style body.
func envelopeServer(status int, body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func TestSendReturnsDataAndSize(t *testing.T) {
	body := `{"meta":{"result_code":200},"data":{"tasks":[{},{}]}}`
	srv := envelopeServer(http.StatusOK, body)
	defer srv.Close()
	c := newClient(srv.URL, 1)
	data, n, err := c.call(context.Background(), "tasks.get_all_ex", "application/json", []byte("{}"))
	if err != nil || n != len(body) {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if err := listLen("tasks", 2, 2)(data); err != nil {
		t.Fatal(err)
	}
	if err := listLen("tasks", 3, 3)(data); err == nil {
		t.Fatal("expected a length mismatch")
	}
}

func TestSendReportsResultCodeError(t *testing.T) {
	srv := envelopeServer(http.StatusOK, `{"meta":{"result_code":400,"result_msg":"bad"},"data":{}}`)
	defer srv.Close()
	if _, _, err := newClient(srv.URL, 1).call(context.Background(), "x", "application/json", []byte("{}")); err == nil {
		t.Fatal("expected an error for result_code 400")
	}
}

func TestMeasureCountsRequests(t *testing.T) {
	srv := envelopeServer(http.StatusOK, `{"meta":{"result_code":200},"data":{}}`)
	defer srv.Close()
	sc := scenario{name: "x", endpoint: "x", contentType: "application/json", build: func(*rand.Rand) []byte { return []byte("{}") }}
	o := &loadOptions{duration: 100 * time.Millisecond}
	res := measure(context.Background(), newClient(srv.URL, 2), sc, 2, o, false)
	if res.Requests == 0 || res.Errors != 0 || res.RPS <= 0 {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestAggregateMedianAndRange(t *testing.T) {
	res := aggregate([]result{{RPS: 10, StartMs: 1, EndMs: 2}, {RPS: 30, StartMs: 3, EndMs: 4}, {RPS: 20, StartMs: 5, EndMs: 6}})
	if res.RPS != 20 || res.RPSMin != 10 || res.RPSMax != 30 || res.Reps != 3 || res.StartMs != 1 || res.EndMs != 6 {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestPercentileNearestRank(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	for p, want := range map[float64]time.Duration{0.50: 50 * time.Millisecond, 0.95: 95 * time.Millisecond, 0.99: 99 * time.Millisecond} {
		if got := percentile(d, p); got != want {
			t.Errorf("p%v = %v, want %v", p, got, want)
		}
	}
}

func TestSummarizeCountsErrors(t *testing.T) {
	s := []sample{{d: time.Millisecond, bytes: 10}, {err: errTest}, {d: 3 * time.Millisecond, bytes: 30}}
	res := summarize("x", 2, s, time.Second)
	if res.Requests != 3 || res.Errors != 1 || res.AvgBytes != 20 || res.FirstError == "" {
		t.Fatalf("unexpected result %+v", res)
	}
}

var errTest = &testError{}

type testError struct{}

func (*testError) Error() string { return "boom" }
