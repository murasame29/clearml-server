package eventmetric

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearml/clearml-server/internal/application/registry"
	"github.com/clearml/clearml-server/internal/model"
)

// j decodes a JSON literal the way the Elasticsearch store does.
func j(t testing.TB, text string) obj {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out obj
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("invalid test json: %v\n%s", err, text)
	}
	return out
}

type searchCall struct {
	Index string
	Body  obj
	Opts  SearchOptions
}

type fakeStore struct {
	mu       sync.Mutex
	missing  map[string]bool
	respond  func(index string, body obj, opts SearchOptions) (obj, error)
	scrolls  map[string]obj
	cleared  []string
	counts   map[string]int64
	searches []searchCall
}

func newFakeStore() *fakeStore {
	return &fakeStore{missing: map[string]bool{}, scrolls: map[string]obj{}, counts: map[string]int64{}}
}

func (f *fakeStore) IndexExists(_ context.Context, index string) (bool, error) {
	return !f.missing[index], nil
}

func (f *fakeStore) Search(_ context.Context, index string, body obj, opts SearchOptions) (obj, error) {
	f.mu.Lock()
	f.searches = append(f.searches, searchCall{Index: index, Body: body, Opts: opts})
	respond := f.respond
	f.mu.Unlock()
	if respond == nil {
		return obj{}, nil
	}
	return respond(index, body, opts)
}

// SearchHistogram converts the generic canned response the way the Elasticsearch adapter decodes it.
func (f *fakeStore) SearchHistogram(ctx context.Context, index string, body obj, agg string) ([]MetricHistogram, error) {
	res, err := f.Search(ctx, index, body, SearchOptions{})
	if err != nil {
		return nil, err
	}
	var out []MetricHistogram
	for _, mb := range bucketsOf(nget(res, "aggregations", "metrics")) {
		m := MetricHistogram{Key: mb["key"]}
		for _, vb := range bucketsOf(mb["variants"]) {
			v := VariantHistogram{Key: vb["key"]}
			for _, b := range bucketsOf(vb[agg]) {
				v.Buckets = append(v.Buckets, HistogramBucket{Key: b["key"], KeyAsString: b["key_as_string"], Avg: nget(b, "avg_val", "value")})
			}
			m.Variants = append(m.Variants, v)
		}
		out = append(out, m)
	}
	return out, nil
}

func (f *fakeStore) Scroll(_ context.Context, scrollID, _ string) (obj, error) {
	return f.scrolls[scrollID], nil
}

func (f *fakeStore) ClearScroll(_ context.Context, scrollID string) error {
	f.cleared = append(f.cleared, scrollID)
	return nil
}

func (f *fakeStore) Count(_ context.Context, index string, _ obj) (int64, error) {
	return f.counts[index], nil
}

func (f *fakeStore) lastSearch(t testing.TB) searchCall {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.searches) == 0 {
		t.Fatal("no search was executed")
	}
	return f.searches[len(f.searches)-1]
}

type fakeEntities struct {
	entities map[string]Entity
	models   map[string]Entity
	labels   map[MetricKey]string
	updates  map[string]map[string]int64
	// projects maps an entity id to its project, and lastDenied records the filter of the latest Find.
	projects   map[string]string
	lastDenied []string
}

func (f *fakeEntities) Find(_ context.Context, company string, ids []string, modelEvents bool, denied []string) ([]Entity, error) {
	f.lastDenied = denied
	source := f.entities
	if modelEvents {
		source = f.models
	}
	var out []Entity
	for _, id := range ids {
		e, ok := source[id]
		if ok && slices.Contains(denied, f.projects[id]) {
			continue
		}
		if ok && (e.Company == company || e.Company == "") {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeEntities) XAxisLabels(context.Context, string, bool) (map[MetricKey]string, error) {
	return f.labels, nil
}

func (f *fakeEntities) MetricUpdateTimes(context.Context, []string, EventType) (map[string]map[string]int64, error) {
	return f.updates, nil
}

type fakeStates struct {
	mu   sync.Mutex
	data map[string]string
}

func (f *fakeStates) Get(_ context.Context, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.data[key]
	return v, ok, nil
}

func (f *fakeStates) Set(_ context.Context, key, value string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[key] = value
	return nil
}

type harness struct {
	svc      *Service
	store    *fakeStore
	entities *fakeEntities
	states   *fakeStates
	registry *registry.Registry
}

func newHarness(t testing.TB) *harness {
	t.Helper()
	h := &harness{
		store: newFakeStore(),
		entities: &fakeEntities{
			entities: map[string]Entity{
				"t1": {ID: "t1", Name: "task one", Status: "created", Company: "c1"},
				"t2": {ID: "t2", Name: "task two", Status: "stopped", Company: "c1"},
				"t3": {ID: "t3", Name: "public task", Company: "", CompanyOrigin: "c2"},
			},
			models: map[string]Entity{"m1": {ID: "m1", Name: "model one", Company: "c1"}},
		},
		states:   &fakeStates{data: map[string]string{}},
		registry: registry.New(),
	}
	settings := DefaultSettings()
	h.svc = NewService(h.store, h.entities, h.states, settings, nil)
	if err := h.svc.Register(h.registry); err != nil {
		t.Fatalf("register: %v", err)
	}
	return h
}

// call invokes the endpoint resolved for the given version and returns the response.
func (h *harness) call(t testing.TB, name string, version model.Version, data map[string]any) *model.Response {
	t.Helper()
	endpoint, ok := h.registry.Resolve(name, version)
	if !ok {
		t.Fatalf("endpoint %s not registered for %s", name, version)
	}
	req := &model.Request{
		EndpointName: name,
		Data:         data,
		Identity:     &model.Identity{CompanyID: "c1"},
	}
	return endpoint.Handler(context.Background(), req)
}

func (h *harness) ok(t testing.TB, name string, version model.Version, data map[string]any) obj {
	t.Helper()
	resp := h.call(t, name, version, data)
	if resp.Code != http.StatusOK {
		t.Fatalf("%s: code %d subcode %d: %s", name, resp.Code, resp.Subcode, resp.Message)
	}
	return normalize(t, resp.Data)
}

// normalize round-trips the data through JSON so assertions see wire types.
func normalize(t testing.TB, data any) obj {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	return j(t, string(raw))
}

func v(major, minor int) model.Version { return model.Version{Major: major, Minor: minor} }

func hasKey(body obj, path ...string) bool { return nget(body, path...) != nil }

func jsonEqual(t testing.TB, got any, want string) {
	t.Helper()
	g, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var w any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad expectation: %v", err)
	}
	wb, _ := json.Marshal(w)
	var gv any
	_ = json.Unmarshal(g, &gv)
	gb, _ := json.Marshal(gv)
	if !bytes.Equal(gb, wb) {
		t.Fatalf("got  %s\nwant %s", gb, wb)
	}
}

func mustMarshal(t testing.TB, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

func mustMarshalAny(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(raw)
}
