package eventingest

import (
	"fmt"
	"sort"
	"strings"
)

var validLogFields = map[string]struct{}{"asctime": {}, "timestamp": {}, "level": {}, "worker": {}, "msg": {}}

type formatField struct {
	literal string
	name    string
	conv    string
	spec    string
	isField bool
}

// parseFormat splits a Python str.format template into literals and fields.
func parseFormat(tpl string) ([]formatField, error) {
	var out []formatField
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			out = append(out, formatField{literal: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(tpl); i++ {
		c := tpl[i]
		switch c {
		case '{':
			if i+1 < len(tpl) && tpl[i+1] == '{' {
				lit.WriteByte('{')
				i++
				continue
			}
			end := strings.IndexByte(tpl[i+1:], '}')
			if i+1 >= len(tpl) {
				return out, fmt.Errorf("Single '{' encountered in format string")
			}
			if end < 0 {
				return out, fmt.Errorf("expected '}' before end of string")
			}
			body := tpl[i+1 : i+1+end]
			i += end + 1
			f := formatField{isField: true}
			if idx := strings.IndexByte(body, ':'); idx >= 0 {
				f.spec = body[idx+1:]
				body = body[:idx]
			}
			if idx := strings.IndexByte(body, '!'); idx >= 0 {
				f.conv = body[idx+1:]
				body = body[:idx]
			}
			f.name = body
			flush()
			out = append(out, f)
		case '}':
			if i+1 < len(tpl) && tpl[i+1] == '}' {
				lit.WriteByte('}')
				i++
				continue
			}
			return out, fmt.Errorf("Single '}' encountered in format string")
		default:
			lit.WriteByte(c)
		}
	}
	flush()
	return out, nil
}

func splitFieldName(name string) (first, rest string) {
	if i := strings.IndexAny(name, ".["); i >= 0 {
		return name[:i], name[i:]
	}
	return name, ""
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// validateLineFormat mirrors the Python validation that formats with None values.
// It returns the invalid placeholders or a format error message.
func validateLineFormat(tpl string) (placeholders []string, errMsg string) {
	fields, perr := parseFormat(tpl)
	invalid := map[string]struct{}{}
	for _, f := range fields {
		if !f.isField {
			continue
		}
		first, rest := splitFieldName(f.name)
		if first == "" || isDigits(first) {
			idx := "0"
			if first != "" {
				idx = first
			}
			return nil, fmt.Sprintf("Replacement index %s out of range for positional args tuple", idx)
		}
		if _, ok := validLogFields[first]; !ok {
			invalid[first] = struct{}{}
		}
		if strings.HasPrefix(rest, ".") {
			attr := strings.TrimPrefix(rest, ".")
			if i := strings.IndexAny(attr, ".["); i >= 0 {
				attr = attr[:i]
			}
			return nil, fmt.Sprintf("'NoneType' object has no attribute '%s'", attr)
		}
		if strings.HasPrefix(rest, "[") {
			return nil, "'NoneType' object is not subscriptable"
		}
		if f.conv != "" && f.conv != "s" && f.conv != "r" && f.conv != "a" {
			return nil, fmt.Sprintf("Unknown conversion specifier %s", f.conv)
		}
		if f.spec != "" {
			return nil, "unsupported format string passed to NoneType.__format__"
		}
	}
	if perr != nil {
		return nil, perr.Error()
	}
	for k := range invalid {
		placeholders = append(placeholders, k)
	}
	sort.Strings(placeholders)
	return placeholders, ""
}

func pyRepr(v any) string {
	s, ok := v.(string)
	if !ok {
		return pyStr(v)
	}
	quote := "'"
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = `"`
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	s = strings.ReplaceAll(s, "\t", `\t`)
	if quote == "'" {
		s = strings.ReplaceAll(s, "'", `\'`)
	}
	return quote + s + quote
}

// renderLine applies a validated template to an event; a missing key yields its quoted name.
func renderLine(fields []formatField, ev map[string]any) (string, string) {
	var sb strings.Builder
	for _, f := range fields {
		if !f.isField {
			sb.WriteString(f.literal)
			continue
		}
		v, ok := ev[f.name]
		if !ok {
			return "", "'" + f.name + "'"
		}
		switch f.conv {
		case "r", "a":
			sb.WriteString(pyRepr(v))
		default:
			sb.WriteString(pyStr(v))
		}
	}
	return sb.String(), ""
}
