package asyncjob

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"
)

const (
	listLimit      = 10000
	persistTimeout = 30 * time.Second
)

// Deleter applies the deletion decisions for a storage.
type Deleter struct {
	Repo       Repository
	Logger     *slog.Logger
	MaxRetries int
}

// persistCtx keeps DB updates running after shutdown is requested so no attempt is left half recorded.
func persistCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
}

func (d *Deleter) markRetryFailed(ctx context.Context, ids []string, reason string) {
	if len(ids) == 0 {
		return
	}
	pctx, cancel := persistCtx(ctx)
	defer cancel()
	if err := d.Repo.MarkRetryFailed(pctx, ids, reason, d.MaxRetries); err != nil {
		d.Logger.Error("failed to record deletion retry", "error", err)
	}
}

func (d *Deleter) markFailed(ctx context.Context, ids []string, reason string) {
	if len(ids) == 0 {
		return
	}
	pctx, cancel := persistCtx(ctx)
	defer cancel()
	if err := d.Repo.MarkFailed(pctx, ids, reason); err != nil {
		d.Logger.Error("failed to record deletion failure", "error", err)
	}
}

func ids(urls []URL) []string {
	res := make([]string, len(urls))
	for i, u := range urls {
		res[i] = u.ID
	}
	return res
}

// DeleteURLs processes one batch of eligible URLs of the given storage.
func (d *Deleter) DeleteURLs(ctx context.Context, q Query, storage Storage) error {
	urls, err := d.Repo.List(ctx, q, listLimit)
	if err != nil {
		return fmt.Errorf("list urls: %w", err)
	}
	if len(urls) == 0 {
		return nil
	}

	for _, group := range storage.GroupURLs(urls) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if group.Base == "" {
			msg := fmt.Sprintf("Invalid %s url or missing %s configuration for account", storage.Name(), storage.Name())
			d.markFailed(ctx, ids(group.URLs), msg)
			d.Logger.Warn("failed to delete files", "storage", storage.Name(), "count", len(group.URLs), "reason", msg)
			continue
		}

		client, err := storage.NewClient(ctx, group.Base, group.URLs)
		if err != nil {
			d.markRetryFailed(ctx, ids(group.URLs), err.Error())
			d.Logger.Warn("failed to delete files", "storage", storage.Name(), "count", len(group.URLs), "reason", err.Error())
			continue
		}

		size := max(client.ChunkSize(), 1)
		for start := 0; start < len(group.URLs); start += size {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			d.deleteChunk(ctx, storage, client, group.URLs[start:min(start+size, len(group.URLs))])
		}
	}
	return nil
}

func (d *Deleter) deleteChunk(ctx context.Context, storage Storage, client Client, chunk []URL) {
	var paths []string
	pathToIDs := map[string][]string{}
	pending := map[string]struct{}{}
	for _, u := range chunk {
		path, err := client.Path(u)
		if err != nil {
			d.markFailed(ctx, []string{u.ID}, err.Error())
			d.Logger.Warn("error getting path", "url", u.URL, "reason", err.Error())
			continue
		}
		paths = append(paths, path)
		pathToIDs[path] = append(pathToIDs[path], u.ID)
		pending[u.ID] = struct{}{}
	}
	if len(paths) == 0 {
		return
	}

	deleted, failed, err := client.DeleteMany(ctx, paths)
	if err != nil {
		d.markRetryFailed(ctx, sortedKeys(pending), err.Error())
		d.Logger.Warn("error deleting files", "storage", storage.Name(), "count", len(paths), "reason", err.Error())
		return
	}

	failedIDs := map[string]struct{}{}
	reasons := make([]string, 0, len(failed))
	for reason := range failed {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	for _, reason := range reasons {
		errIDs := collectIDs(pathToIDs, failed[reason])
		d.markRetryFailed(ctx, sortedKeys(errIDs), reason)
		d.Logger.Warn("failed to delete files", "storage", storage.Name(), "count", len(errIDs), "reason", reason)
		for id := range errIDs {
			failedIDs[id] = struct{}{}
		}
	}

	deletedIDs := collectIDs(pathToIDs, deleted)
	if len(deletedIDs) > 0 {
		pctx, cancel := persistCtx(ctx)
		if err := d.Repo.Delete(pctx, sortedKeys(deletedIDs)); err != nil {
			d.Logger.Error("failed to remove deleted urls", "error", err)
		} else {
			d.Logger.Info("files deleted", "storage", storage.Name(), "count", len(deletedIDs))
		}
		cancel()
	}

	var missing []string
	for id := range pending {
		_, isDeleted := deletedIDs[id]
		_, isFailed := failedIDs[id]
		if !isDeleted && !isFailed {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	d.markRetryFailed(ctx, missing, "Not succeeded")
}

func collectIDs(pathToIDs map[string][]string, paths []string) map[string]struct{} {
	res := map[string]struct{}{}
	for _, p := range paths {
		for _, id := range pathToIDs[p] {
			res[id] = struct{}{}
		}
	}
	return res
}

func sortedKeys(m map[string]struct{}) []string {
	res := make([]string, 0, len(m))
	for k := range m {
		res = append(res, k)
	}
	sort.Strings(res)
	return res
}
