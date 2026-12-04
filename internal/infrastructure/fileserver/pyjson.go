package fileserver

import (
	"fmt"
	"strings"
	"unicode/utf16"

	app "github.com/clearml/clearml-server/internal/application/fileserver"
)

// The helpers below reproduce Python json.dumps output (ensure_ascii, ", " and ": " separators).

func pyString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r < 0x20 || (r >= 0x80 && r < 0x10000):
			fmt.Fprintf(&b, `\u%04x`, r)
		case r >= 0x10000:
			r1, r2 := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, r1, r2)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func pyStringList(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = pyString(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func pyBatchResult(r app.BatchResult) string {
	deleted := make([]string, len(r.Deleted))
	for i, kv := range r.Deleted {
		deleted[i] = pyString(kv.Key) + ": " + pyString(kv.Value)
	}
	errs := make([]string, len(r.Errors))
	for i, g := range r.Errors {
		errs[i] = pyString(g.Message) + ": " + pyStringList(g.Files)
	}
	return `{"deleted": {` + strings.Join(deleted, ", ") + `}, "errors": {` + strings.Join(errs, ", ") + `}}`
}
