package prepopulate

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/clearml/clearml-server/internal/model"
)

func importEvents(ctx context.Context, sink EventSink, file *zip.File, companyID, userID, taskID string) error {
	raw, err := readZipFile(file)
	if err != nil {
		return err
	}
	lines := jsonLines(raw)
	identity := &model.Identity{UserID: userID, CompanyID: companyID, Role: "admin"}
	for start := 0; start < len(lines); start += 1000 {
		end := min(start+1000, len(lines))
		events := make([]map[string]any, 0, end-start)
		for _, line := range lines[start:end] {
			decoder := json.NewDecoder(bytes.NewBufferString(line))
			decoder.UseNumber()
			var event map[string]any
			if err := decoder.Decode(&event); err != nil {
				return fmt.Errorf("decode events for task %s: %w", taskID, err)
			}
			event["task"] = taskID
			event["company_id"] = companyID
			event["allow_locked"] = true
			events = append(events, event)
		}
		if err := sink.AddEvents(ctx, companyID, identity, events, ""); err != nil {
			return fmt.Errorf("import events: add events: %w", err)
		}
	}
	return nil
}
