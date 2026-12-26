package launchstore

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/clearml/clearml-server/internal/application/launcher/domain"
)

// TestLaunchStore needs a throwaway MongoDB addressed by CLEARML_TEST_MONGO_URI.
func TestLaunchStore(t *testing.T) {
	uri := os.Getenv("CLEARML_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("CLEARML_TEST_MONGO_URI is not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("launchstore_t" + time.Now().Format("150405"))
	defer db.Drop(ctx)
	if err := EnsureIndexes(ctx, db); err != nil {
		t.Fatal(err)
	}
	s := New(db, nil)
	queue := domain.Queue{ID: domain.QueueID("ns", "lq"), Name: "lq", Namespace: "ns", LocalQueue: "lq", Default: true}
	if err := s.Replace(ctx, []domain.Queue{queue}); err != nil {
		t.Fatal(err)
	}

	t.Run("catalog replace prunes removed queues", func(t *testing.T) {
		other := domain.Queue{ID: domain.QueueID("ns", "gone"), Name: "gone", Namespace: "ns", LocalQueue: "gone"}
		if err := s.Replace(ctx, []domain.Queue{queue, other}); err != nil {
			t.Fatal(err)
		}
		if err := s.Replace(ctx, []domain.Queue{queue}); err != nil {
			t.Fatal(err)
		}
		list, err := s.List(ctx)
		if err != nil || len(list) != 1 || list[0] != queue {
			t.Fatalf("list = %+v, %v", list, err)
		}
		if q, err := s.GetByName(ctx, "lq"); err != nil || q == nil || q.ID != queue.ID {
			t.Fatalf("by name = %+v, %v", q, err)
		}
	})

	t.Run("request for an unknown queue is rejected", func(t *testing.T) {
		if err := s.Request(ctx, "c", "t0", "missing"); err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("a claimed request is invisible to other replicas until the lease expires", func(t *testing.T) {
		if err := s.Request(ctx, "c", "t1", queue.ID); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		claims := make(chan *domain.Request, 8)
		for range 8 {
			wg.Go(func() {
				r, err := s.Claim(ctx, "replica", time.Minute)
				if err != nil {
					t.Error(err)
				}
				claims <- r
			})
		}
		wg.Wait()
		close(claims)
		n := 0
		for r := range claims {
			if r != nil {
				n++
				if r.TaskID != "t1" || r.Seq != 1 || r.Namespace != "ns" || r.LocalQueue != "lq" || r.Attempts != 1 {
					t.Fatalf("claimed %+v", r)
				}
			}
		}
		if n != 1 {
			t.Fatalf("%d replicas claimed the same request", n)
		}
	})

	t.Run("launch, cancel and supersede", func(t *testing.T) {
		if err := s.MarkLaunched(ctx, domain.Request{TaskID: "t1", Seq: 1}, "job-1"); err != nil {
			t.Fatal(err)
		}
		launched, err := s.Launched(ctx)
		if err != nil || len(launched) != 1 || launched[0].JobName != "job-1" || launched[0].LaunchedAt.IsZero() {
			t.Fatalf("launched = %+v, %v", launched, err)
		}
		if n, _ := s.CountActive(ctx, queue.ID); n != 1 {
			t.Fatalf("active = %d", n)
		}
		if ok, _ := s.Cancel(ctx, "other", "t1"); ok {
			t.Fatal("a company must not cancel another company's request")
		}
		if ok, err := s.Cancel(ctx, "c", "t1"); err != nil || !ok {
			t.Fatalf("cancel = %v, %v", ok, err)
		}
		if l, _ := s.Launched(ctx); len(l) != 0 {
			t.Fatal("a cancelled request must leave the sync list")
		}
		r, err := s.Claim(ctx, "replica", time.Minute)
		if err != nil || r == nil || r.Desired != domain.DesiredCancel {
			t.Fatalf("claim of cancel = %+v, %v", r, err)
		}
		if err := s.MarkDone(ctx, "t1", 99); err != nil {
			t.Fatal(err)
		}
		if ok, _ := s.Cancel(ctx, "c", "t1"); !ok {
			t.Fatal("a request of another Seq must not be ended")
		}
		if err := s.MarkDone(ctx, "t1", 1); err != nil {
			t.Fatal(err)
		}
		if ok, _ := s.Cancel(ctx, "c", "t1"); ok {
			t.Fatal("cancel of a finished request must report false")
		}
		if err := s.Request(ctx, "c", "t1", queue.ID); err != nil {
			t.Fatal(err)
		}
		r, err = s.Claim(ctx, "replica", time.Minute)
		if err != nil || r == nil || r.Seq != 2 || r.Desired != domain.DesiredRun || r.Attempts != 1 {
			t.Fatalf("re-enqueue claim = %+v, %v", r, err)
		}
	})

	t.Run("a superseded launch does not overwrite the new request", func(t *testing.T) {
		if err := s.Request(ctx, "c", "t2", queue.ID); err != nil {
			t.Fatal(err)
		}
		old, _ := s.Claim(ctx, "replica", time.Minute)
		if err := s.Request(ctx, "c", "t2", queue.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.MarkLaunched(ctx, *old, "stale"); err != nil {
			t.Fatal(err)
		}
		r, err := s.Claim(ctx, "replica", time.Minute)
		if err != nil || r == nil || r.TaskID != "t2" || r.Seq != 2 {
			t.Fatalf("claim = %+v, %v", r, err)
		}
	})
}
