package apicompat

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/clearml/clearml-server/internal/model"
	"github.com/clearml/clearml-server/internal/model/apierr"
)

// ValidateRequest reproduces the Python jsonmodels request validation for the
// endpoint version. It returns nil when the request is valid or no model is
// registered. Validation happens before the endpoint handler, matching the
// Python service pipeline.
func ValidateRequest(endpoint string, actual model.Version, data map[string]any) *model.Response {
	meta, ok := ModelFor(endpoint, actual.String())
	if !ok {
		return nil
	}
	if len(meta.RequiredFields) > 0 {
		var missing []string
		for _, name := range meta.RequiredFields {
			if _, present := data[name]; !present {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			msg := "Missing required fields: missing=(" + strings.Join(missing, ", ") + ")"
			return apierr.MissingRequiredFields.WithMessage(msg, "").Response()
		}
	}
	if meta.SchemaValidated {
		// The Python fastjsonschema validator for these schemas references
		// OrderedDict without importing it, so any schema violation surfaces
		// as a 500 NameError. Match that observable behavior.
		if schemaInvalid(meta.Schema, data) {
			return apierr.GeneralError.WithMessage("name 'OrderedDict' is not defined", "").Response()
		}
		return nil
	}
	if meta.Model == nil {
		return nil
	}
	if detail := validateModel(meta.Model, data); detail != "" {
		return apierr.ValidationError.WithMessage("Validation error", strings.ToLower(detail)).Response()
	}
	return nil
}

func validateModel(meta *ModelMeta, data map[string]any) string {
	for _, field := range meta.Fields {
		value, present := data[field.StructureName]
		if !present {
			value, present = data[field.Name]
		}
		if !present || value == nil {
			if field.Required {
				return fmt.Sprintf("error for field '%s'. field is required!", field.Name)
			}
			if field.Class == "ListField" {
				value = []any{}
			} else if field.HasDefault {
				value = field.Default
			} else {
				continue
			}
			if value == nil {
				continue
			}
			if detail := validateValue(field, value, false); detail != "" {
				return detail
			}
			continue
		}
		if detail := validateValue(field, value, true); detail != "" {
			return detail
		}
	}
	return ""
}

func validateValue(field FieldMeta, value any, provided bool) string {
	wrap := func(msg string) string {
		if provided {
			return fmt.Sprintf("error for field '%s': %s.", field.StructureName, msg)
		}
		return fmt.Sprintf("error for field '%s'. %s", field.Name, msg)
	}

	if field.Class == "EmbeddedField" {
		if m, ok := value.(map[string]any); ok {
			for _, embedded := range field.Embedded {
				if detail := validateModel(&embedded, m); detail != "" {
					if provided {
						return fmt.Sprintf("error for field '%s': %s.", field.StructureName, detail)
					}
					return fmt.Sprintf("error for field '%s'. %s", field.Name, detail)
				}
			}
			return ""
		}
	}

	if detail := checkType(field, value); detail != "" {
		return wrap(detail)
	}
	if detail := checkValidators(field.Validators, value); detail != "" {
		return wrap(detail)
	}
	if field.Class == "ListField" {
		items, _ := value.([]any)
		for _, item := range items {
			if len(field.ItemEmbedded) > 0 {
				m, ok := item.(map[string]any)
				if !ok {
					return wrap(fmt.Sprintf(
						"All items must be instances of \"%s\", and not \"%s\".",
						strings.Join(field.ItemTypes, ", "), pythonType(item),
					))
				}
				if detail := validateModel(&field.ItemEmbedded[0], m); detail != "" {
					return wrap(detail)
				}
				continue
			}
			if len(field.ItemTypes) > 0 && !matchesAnyType(item, field.ItemTypes) {
				return wrap(fmt.Sprintf(
					"All items must be instances of \"%s\", and not \"%s\".",
					strings.Join(field.ItemTypes, ", "), pythonType(item),
				))
			}
			if detail := checkValidators(field.ItemValidators, item); detail != "" {
				return wrap(detail)
			}
		}
	}
	return ""
}

func checkType(field FieldMeta, value any) string {
	if value == nil {
		return ""
	}
	switch field.Class {
	case "StringField", "TimeField", "DateField", "DateTimeField":
		if _, ok := value.(string); !ok {
			return typeError(field, value)
		}
	case "IntField":
		switch v := value.(type) {
		case int, int8, int16, int32, int64, float64, json.Number:
			return ""
		case string:
			if _, err := strconv.ParseInt(v, 10, 64); err == nil {
				return ""
			}
			return typeError(field, value)
		default:
			return typeError(field, value)
		}
	case "FloatField":
		switch value.(type) {
		case int, int8, int16, int32, int64, float64, json.Number:
			return ""
		}
		return typeError(field, value)
	case "BoolField":
		// jsonmodels BoolField casts any value through bool().
		return ""
	case "DictField":
		if _, ok := value.(map[string]any); !ok {
			return typeError(field, value)
		}
	case "ListField":
		if _, ok := value.([]any); !ok {
			return typeError(field, value)
		}
	}
	return ""
}

func typeError(field FieldMeta, value any) string {
	return fmt.Sprintf("('value is wrong, expected type \"%s\"', %s)", strings.Join(field.Types, ", "), pythonRepr(value))
}

func checkValidators(validators []ValidatorMeta, value any) string {
	for _, v := range validators {
		switch v.Type {
		case "Length":
			length, ok := valueLength(value)
			if !ok {
				continue
			}
			if v.MinimumValue != nil && float64(length) < *v.MinimumValue {
				return fmt.Sprintf("value '%s' length is lower than allowed minimum '%s'.",
					pythonRepr(value), formatNumber(*v.MinimumValue))
			}
			if v.MaximumValue != nil && float64(length) > *v.MaximumValue {
				return fmt.Sprintf("value '%s' length is bigger than allowed maximum '%s'.",
					pythonRepr(value), formatNumber(*v.MaximumValue))
			}
		case "Enum":
			matched := false
			for _, choice := range v.Choices {
				if fmt.Sprint(choice) == fmt.Sprint(value) {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Sprintf("value '%s' is not a valid choice.", pythonStr(value))
			}
		case "Min":
			if number, ok := toFloat(value); ok && v.MinimumValue != nil {
				if v.Exclusive && number <= *v.MinimumValue {
					return fmt.Sprintf("'%s' is lower or equal than minimum ('%s').", pythonStr(value), formatNumber(*v.MinimumValue))
				}
				if !v.Exclusive && number < *v.MinimumValue {
					return fmt.Sprintf("'%s' is lower than minimum ('%s').", pythonStr(value), formatNumber(*v.MinimumValue))
				}
			}
		case "Max":
			if number, ok := toFloat(value); ok && v.MaximumValue != nil {
				if v.Exclusive && number >= *v.MaximumValue {
					return fmt.Sprintf("'%s' is bigger or equal than maximum ('%s').", pythonStr(value), formatNumber(*v.MaximumValue))
				}
				if !v.Exclusive && number > *v.MaximumValue {
					return fmt.Sprintf("'%s' is bigger than maximum ('%s').", pythonStr(value), formatNumber(*v.MaximumValue))
				}
			}
		case "Regex":
			if v.Pattern != "" {
				if matched, err := regexp.MatchString(v.Pattern, fmt.Sprint(value)); err == nil && !matched {
					return fmt.Sprintf("value \"%s\" did not match pattern \"%s\".", pythonStr(value), v.Pattern)
				}
			}
		}
	}
	return ""
}

func valueLength(value any) (int, bool) {
	switch v := value.(type) {
	case string:
		return len([]rune(v)), true
	case []any:
		return len(v), true
	case map[string]any:
		return len(v), true
	}
	return 0, false
}

func matchesAnyType(value any, types []string) bool {
	for _, t := range types {
		switch t {
		case "str", "string":
			if _, ok := value.(string); ok {
				return true
			}
		case "int", "integer":
			switch value.(type) {
			case int, int8, int16, int32, int64, float64, json.Number:
				return true
			}
		case "float", "number":
			switch value.(type) {
			case int, int8, int16, int32, int64, float64, json.Number:
				return true
			}
		case "bool", "boolean":
			if _, ok := value.(bool); ok {
				return true
			}
		case "dict", "object":
			if _, ok := value.(map[string]any); ok {
				return true
			}
		case "list", "array":
			if _, ok := value.([]any); ok {
				return true
			}
		}
	}
	return false
}

func toFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case float64:
		return v, true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

func pythonType(value any) string {
	switch value.(type) {
	case string:
		return "str"
	case bool:
		return "bool"
	case int, int8, int16, int32, int64, json.Number:
		return "int"
	case float64:
		return "float"
	case []any:
		return "list"
	case map[string]any:
		return "dict"
	case nil:
		return "NoneType"
	}
	return fmt.Sprintf("%T", value)
}

func pythonStr(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		if v {
			return "True"
		}
		return "False"
	case nil:
		return "None"
	case float64:
		return formatNumber(v)
	}
	return fmt.Sprint(value)
}

func pythonRepr(value any) string {
	switch v := value.(type) {
	case string:
		return "'" + strings.ReplaceAll(v, "'", "\\'") + "'"
	case bool:
		if v {
			return "True"
		}
		return "False"
	case nil:
		return "None"
	case float64:
		return formatNumber(v)
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			parts[i] = pythonRepr(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		parts := make([]string, 0, len(v))
		for key, item := range v {
			parts = append(parts, pythonRepr(key)+": "+pythonRepr(item))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(value)
}

func formatNumber(value float64) string {
	if math.Trunc(value) == value && math.Abs(value) < 1e15 {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}
func schemaInvalid(schema map[string]any, data map[string]any) bool {
	if schema == nil {
		return false
	}
	if required, ok := schema["required"].([]any); ok {
		for _, name := range required {
			if _, present := data[fmt.Sprint(name)]; !present {
				return true
			}
		}
	}
	properties, _ := schema["properties"].(map[string]any)
	for name, raw := range properties {
		value, present := data[name]
		if !present || value == nil {
			continue
		}
		prop, _ := raw.(map[string]any)
		typeName, _ := prop["type"].(string)
		switch typeName {
		case "string":
			if _, ok := value.(string); !ok {
				return true
			}
		case "integer":
			switch v := value.(type) {
			case int, int64, float64:
			case json.Number:
				if _, err := v.Int64(); err != nil {
					return true
				}
			default:
				return true
			}
		case "number":
			switch value.(type) {
			case int, int64, float64, json.Number:
			default:
				return true
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return true
			}
		case "array":
			if _, ok := value.([]any); !ok {
				return true
			}
		case "object":
			if _, ok := value.(map[string]any); !ok {
				return true
			}
		}
	}
	return false
}
