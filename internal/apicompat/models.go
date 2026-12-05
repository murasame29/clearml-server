package apicompat

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed models.json
var modelsJSON []byte

// EndpointModel describes the request model the Python server uses for one
// endpoint version. Field order matches jsonmodels' dir() iteration, which is
// the order Python validates fields in.
type EndpointModel struct {
	MinVersion      string         `json:"min_version"`
	RequiredFields  []string       `json:"required_fields"`
	SchemaValidated bool           `json:"schema_validated"`
	Schema          map[string]any `json:"schema"`
	Model           *ModelMeta     `json:"model"`
}

// ModelMeta is one jsonmodels request model.
type ModelMeta struct {
	Class  string      `json:"class"`
	Module string      `json:"module"`
	Fields []FieldMeta `json:"fields"`
}

// FieldMeta is one jsonmodels field.
type FieldMeta struct {
	Name           string          `json:"name"`
	StructureName  string          `json:"structure_name"`
	Class          string          `json:"class"`
	Required       bool            `json:"required"`
	Types          []string        `json:"types"`
	Validators     []ValidatorMeta `json:"validators"`
	Default        any             `json:"default"`
	HasDefault     bool            `json:"has_default"`
	ItemTypes      []string        `json:"item_types"`
	ItemValidators []ValidatorMeta `json:"item_validators"`
	ItemEmbedded   []ModelMeta     `json:"item_embedded"`
	Embedded       []ModelMeta     `json:"embedded"`
}

// ValidatorMeta is a jsonmodels validator attached to a field.
type ValidatorMeta struct {
	Type         string   `json:"type"`
	MinimumValue *float64 `json:"minimum_value"`
	MaximumValue *float64 `json:"maximum_value"`
	Exclusive    bool     `json:"exclusive"`
	Choices      []any    `json:"choices"`
	Pattern      string   `json:"pattern"`
}

var (
	modelsOnce sync.Once
	models     map[string][]EndpointModel
	modelsErr  error
)

// Models returns the Python request models keyed by endpoint name.
func Models() (map[string][]EndpointModel, error) {
	modelsOnce.Do(func() {
		raw := map[string][]EndpointModel{}
		if err := json.Unmarshal(modelsJSON, &raw); err != nil {
			modelsErr = fmt.Errorf("apicompat models: %w", err)
			return
		}
		models = raw
	})
	return models, modelsErr
}

// ModelFor returns the request model registered for the endpoint version.
func ModelFor(endpoint, version string) (*EndpointModel, bool) {
	all, err := Models()
	if err != nil {
		return nil, false
	}
	for i := range all[endpoint] {
		if all[endpoint][i].MinVersion == version {
			return &all[endpoint][i], true
		}
	}
	return nil, false
}
