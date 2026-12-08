package taskread

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/sharedstate"
)

// scrollKeyPrefix is str(GetManyScrollState) of the Python server, which keeps the keys recognizable.
const scrollKeyPrefix = "<class 'apiserver.database.model.base.GetMixin.GetManyScrollState'>/"

type scrollState struct {
	ID       string
	Position int
}

type scrollJSON struct {
	ID       string `json:"_id"`
	Position int    `json:"position"`
}

type scrollStore struct {
	store *sharedstate.Store
	ttl   time.Duration
}

func newScrollStore(store *sharedstate.Store, ttl time.Duration) *scrollStore {
	return &scrollStore{store: store, ttl: ttl}
}

func newScrollID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:])
}

func (s *scrollStore) getOrCreate(ctx context.Context, id string) (*scrollState, error) {
	if s == nil || s.store == nil {
		return nil, contract.InternalError("scroll state storage is not available")
	}
	if id != "" {
		raw, found, err := s.store.Get(ctx, scrollKeyPrefix+id)
		if err != nil {
			return nil, toAPIError(err)
		}
		if found {
			var st scrollJSON
			if jerr := json.Unmarshal([]byte(raw), &st); jerr == nil {
				if st.ID == "" {
					st.ID = id
				}
				return &scrollState{ID: st.ID, Position: st.Position}, nil
			}
		}
	}
	return &scrollState{ID: newScrollID()}, nil
}

func (s *scrollStore) set(ctx context.Context, st *scrollState) error {
	payload, err := json.Marshal(scrollJSON{ID: st.ID, Position: st.Position})
	if err != nil {
		return toAPIError(err)
	}
	if err := s.store.Set(ctx, scrollKeyPrefix+st.ID, string(payload), s.ttl); err != nil {
		return toAPIError(err)
	}
	return nil
}
