// Package dialect switches server-specific query shapes for Amazon DocumentDB. See docs/aws/documentdb.md.
package dialect

import "sync/atomic"

var documentDB atomic.Bool

// UseDocumentDB enables the DocumentDB compatibility mode for the whole process; it is off by default.
func UseDocumentDB(enabled bool) { documentDB.Store(enabled) }

// DocumentDB reports whether the server is Amazon DocumentDB.
func DocumentDB() bool { return documentDB.Load() }
