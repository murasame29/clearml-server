package taskread

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/clearml/clearml-server/internal/application/taskread/contract"
	"github.com/redis/go-redis/v9"
)

// scrollKeyPrefix is str(GetManyScrollState) of the Python server, so both servers share states.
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
	rdb *redis.Client
	ttl time.Duration
}

func newScrollStore(rdb *redis.Client, ttl time.Duration) *scrollStore {
	return &scrollStore{rdb: rdb, ttl: ttl}
}

func newScrollID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:])
}

func (s *scrollStore) getOrCreate(ctx context.Context, id string) (*scrollState, error) {
	if s == nil || s.rdb == nil {
		return nil, contract.InternalError("scroll state storage is not available")
	}
	if id != "" {
		raw, err := s.rdb.Get(ctx, scrollKeyPrefix+id).Bytes()
		switch {
		case err == nil:
			var st scrollJSON
			if jerr := json.Unmarshal(raw, &st); jerr == nil {
				if st.ID == "" {
					st.ID = id
				}
				return &scrollState{ID: st.ID, Position: st.Position}, nil
			}
		case !errors.Is(err, redis.Nil):
			return nil, toAPIError(err)
		}
	}
	return &scrollState{ID: newScrollID()}, nil
}

func (s *scrollStore) set(ctx context.Context, st *scrollState) error {
	payload, err := json.Marshal(scrollJSON{ID: st.ID, Position: st.Position})
	if err != nil {
		return toAPIError(err)
	}
	if err := s.rdb.Set(ctx, scrollKeyPrefix+st.ID, payload, s.ttl).Err(); err != nil {
		return toAPIError(err)
	}
	return nil
}
