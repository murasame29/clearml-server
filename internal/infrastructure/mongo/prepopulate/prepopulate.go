// Package prepopulate imports ClearML's initial data sets into an empty database.
package prepopulate

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/clearml/clearml-server/internal/model"
)

// EventSink is the part of the events service used while importing task events.
type EventSink interface {
	AddEvents(ctx context.Context, companyID string, identity *model.Identity, events []map[string]any, worker string) error
	DeleteTaskEvents(ctx context.Context, companyID string, ids []string) error
}

// Options configures a pre-populate run.
type Options struct {
	ZipFiles       []string
	ArtifactsPath  string
	DefaultCompany string
	FailOnError    bool
	// FeaturedOrder and FeaturedPublicDefault come from services.projects.featured.
	FeaturedOrder         []FeaturedEntry
	FeaturedPublicDefault int
	Logger                *slog.Logger
	Now                   func() time.Time
}

func (o Options) logger() *slog.Logger {
	if o.Logger != nil {
		return o.Logger
	}
	return slog.Default()
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

// Run imports every configured zip file. It is intended to be called once on an empty database.
func Run(ctx context.Context, backend, auth *mongo.Database, events EventSink, opts Options) error {
	files, err := resolveZipFiles(opts)
	if err != nil {
		return err
	}
	for _, path := range files {
		opts.logger().Info("pre-populating", "file", path)
		if err := importZip(ctx, backend, auth, events, opts, path); err != nil {
			return fmt.Errorf("pre-populate %s: %w", path, err)
		}
	}
	return UpdateFeaturedProjectsOrder(ctx, backend, opts.FeaturedOrder, opts.FeaturedPublicDefault)
}

func resolveZipFiles(opts Options) ([]string, error) {
	var files []string
	for _, entry := range opts.ZipFiles {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		info, err := os.Stat(entry)
		switch {
		case err == nil && info.IsDir():
			matches, err := filepath.Glob(filepath.Join(entry, "*.zip"))
			if err != nil {
				return nil, fmt.Errorf("list pre-populate directory %s: %w", entry, err)
			}
			sort.Strings(matches)
			files = append(files, matches...)
		case err == nil:
			files = append(files, entry)
		default:
			msg := "invalid pre-populate zip file"
			if opts.FailOnError {
				return nil, fmt.Errorf("%s: %s", msg, entry)
			}
			opts.logger().Warn(msg, "file", entry)
		}
	}
	return files, nil
}

func importZip(ctx context.Context, backend, auth *mongo.Database, events EventSink, opts Options, path string) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("import zip: open reader: %w", err)
	}
	defer reader.Close()

	metadata, err := readMetadata(reader.File)
	if err != nil {
		opts.logger().Warn("failed reading pre-populate metadata", "error", err)
	}
	companyID := ""
	if public, ok := metadata["public"].(bool); ok && !public {
		companyID = opts.DefaultCompany
	}
	userID, userName := "__allegroai__", "Allegro.ai"
	if id, _ := metadata["user_id"].(string); id != "" {
		userID = id
	}
	if name, _ := metadata["user_name"].(string); name != "" {
		userName = name
	}

	userMapping, err := importUsers(ctx, backend, auth, reader.File, companyID)
	if err != nil {
		return err
	}
	if err := ensureBackendUser(ctx, backend, userID, userName, companyID); err != nil {
		return err
	}

	var tasks []importedTask
	projectCount := 0
	for _, file := range reader.File {
		if !isEntityFile(file.Name) {
			continue
		}
		kind := entityKind(file.Name)
		docs, err := readEntityDocs(file)
		if err != nil {
			return err
		}
		for _, doc := range docs {
			if err := importEntity(ctx, backend, events, opts, kind, companyID, userID, userMapping, metadata, doc, &projectCount); err != nil {
				return err
			}
			if kind == "task" {
				tasks = append(tasks, importedTask{
					id:         stringField(doc, "_id"),
					user:       stringField(doc, "user"),
					lastUpdate: timeField(doc["last_update"]),
				})
			}
		}
	}

	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].lastUpdate.Before(tasks[j].lastUpdate) })
	for _, task := range tasks {
		file := findEventsFile(reader.File, task.id)
		if file == nil || events == nil {
			continue
		}
		if err := importEvents(ctx, events, file, companyID, task.user, task.id); err != nil {
			return err
		}
	}

	if opts.ArtifactsPath != "" {
		if info, err := os.Stat(opts.ArtifactsPath); err == nil && info.IsDir() {
			if err := extractArtifactsFile(path, opts.ArtifactsPath); err != nil {
				return err
			}
		}
	}
	return nil
}

type importedTask struct {
	id         string
	user       string
	lastUpdate time.Time
}

func readMetadata(files []*zip.File) (map[string]any, error) {
	file := findFile(files, "metadata.json")
	if file == nil {
		return map[string]any{}, nil
	}
	raw, err := readZipFile(file)
	if err != nil {
		return nil, err
	}
	var metadata map[string]any
	if err := jsonUnmarshal(raw, &metadata); err != nil {
		return nil, err
	}
	return metadata, nil
}

func isEntityFile(name string) bool {
	if strings.HasSuffix(name, "_events.json") {
		return false
	}
	if name == "metadata.json" || name == "users.json" {
		return false
	}
	return entityKind(name) != ""
}

func entityKind(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), ".json")
	switch {
	case strings.HasSuffix(base, ".Task"):
		return "task"
	case strings.HasSuffix(base, ".Project"):
		return "project"
	case strings.HasSuffix(base, ".Model"):
		return "model"
	}
	return ""
}

func readEntityDocs(file *zip.File) ([]bson.M, error) {
	raw, err := readZipFile(file)
	if err != nil {
		return nil, err
	}
	var docs []bson.M
	for _, line := range jsonLines(raw) {
		var doc bson.M
		if err := bson.UnmarshalExtJSON([]byte(line), false, &doc); err != nil {
			return nil, fmt.Errorf("decode %s: %w", file.Name, err)
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

func readZipFile(file *zip.File) ([]byte, error) {
	r, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("read zip file: open: %w", err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read zip file: read all: %w", err)
	}
	return data, nil
}

func findFile(files []*zip.File, name string) *zip.File {
	for _, file := range files {
		if file.Name == name {
			return file
		}
	}
	return nil
}

func findEventsFile(files []*zip.File, taskID string) *zip.File {
	suffix := taskID + "_events.json"
	for _, file := range files {
		if strings.HasSuffix(file.Name, suffix) {
			return file
		}
	}
	return nil
}

func jsonLines(raw []byte) []string {
	var lines []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimSpace(strings.TrimLeft(line, "["))
		line = strings.TrimSpace(strings.TrimRight(line, ",]"))
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func stringField(doc bson.M, key string) string {
	value, _ := doc[key].(string)
	return value
}

func timeField(value any) time.Time {
	switch v := value.(type) {
	case time.Time:
		return v.UTC()
	case bson.DateTime:
		return time.UnixMilli(int64(v)).UTC()
	case int64:
		return time.UnixMilli(v).UTC()
	case int32:
		return time.UnixMilli(int64(v)).UTC()
	}
	return time.Time{}
}

func extractArtifactsFile(zipPath, dest string) error {
	path := strings.TrimSuffix(zipPath, filepath.Ext(zipPath)) + ".artifacts"
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("extract artifacts file: open: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("extract artifacts file: stat: %w", err)
	}
	archive, err := zip.NewReader(file, info.Size())
	if err != nil {
		return fmt.Errorf("extract artifacts file: new reader: %w", err)
	}
	for _, item := range archive.File {
		name := filepath.Clean(item.Name)
		if name == "." || strings.HasPrefix(name, ".."+string(filepath.Separator)) || filepath.IsAbs(name) {
			continue
		}
		target := filepath.Join(dest, name)
		if item.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("extract artifacts file: mkdir all: %w", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("extract artifacts file: mkdir all: %w", err)
		}
		src, err := item.Open()
		if err != nil {
			return fmt.Errorf("extract artifacts file: open: %w", err)
		}
		dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, item.Mode())
		if err != nil {
			src.Close()
			return fmt.Errorf("extract artifacts file: open file: %w", err)
		}
		_, copyErr := io.Copy(dst, src)
		closeErr := dst.Close()
		src.Close()
		if copyErr != nil {
			return fmt.Errorf("extract artifacts file: copy: %w", copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("extract artifacts file: close: %w", closeErr)
		}
	}
	return nil
}
