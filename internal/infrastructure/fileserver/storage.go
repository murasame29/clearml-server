package fileserver

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode"
)

// Storage maps request paths onto a root directory without escaping it.
type Storage struct {
	Root string
	// CompanyPrefixed makes DeleteMany expect "<company>/<path>" entries (internal callers only).
	CompanyPrefixed bool
}

var companyIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidCompanyID reports whether id is safe to use as a single directory name.
func ValidCompanyID(id string) bool { return companyIDPattern.MatchString(id) }

func hasParentSegment(p string) bool {
	return slices.Contains(strings.Split(strings.ReplaceAll(p, "\\", "/"), "/"), "..")
}

// SafeJoin mirrors werkzeug safe_join: it returns false for absolute or parent-escaping paths.
func (s Storage) SafeJoin(p string) (string, bool) {
	if strings.ContainsRune(p, 0) {
		return "", false
	}
	n := path.Clean(p)
	if path.IsAbs(n) || n == ".." || strings.HasPrefix(n, "../") {
		return "", false
	}
	return filepath.Join(s.Root, filepath.FromSlash(n)), true
}

// IsFile reports whether the resolved path exists and is a regular file (following symlinks).
func IsFile(full string) bool {
	st, err := os.Stat(full)
	return err == nil && st.Mode().IsRegular()
}

// KV is an ordered key/value pair so JSON output keeps insertion order.
type KV struct {
	Key   string
	Value string
}

// ErrorGroup lists the files that failed with one message.
type ErrorGroup struct {
	Message string
	Files   []string
}

// BatchResult is the outcome of DeleteMany.
type BatchResult struct {
	Deleted []KV
	Errors  []ErrorGroup
}

func (r *BatchResult) addDeleted(file, p string) {
	for i := range r.Deleted {
		if r.Deleted[i].Key == file {
			r.Deleted[i].Value = p
			return
		}
	}
	r.Deleted = append(r.Deleted, KV{file, p})
}

func (r *BatchResult) addError(msg, file string) {
	for i := range r.Errors {
		if r.Errors[i].Message == msg {
			r.Errors[i].Files = append(r.Errors[i].Files, file)
			return
		}
	}
	r.Errors = append(r.Errors, ErrorGroup{msg, []string{file}})
}

// belowCompanyRoot reports whether full lies strictly inside "<root>/<valid company>/".
func (s Storage) belowCompanyRoot(full string) bool {
	rel, err := filepath.Rel(filepath.Clean(s.Root), filepath.Clean(full))
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	return len(parts) >= 2 && ValidCompanyID(parts[0])
}

// DeleteMany deletes files or folders, treating each entry as URL-quoted (plus as space).
func (s Storage) DeleteMany(files []string) BatchResult {
	var res BatchResult
	for _, file := range files {
		p := UnquotePlus(file)
		if p == "" || strings.Trim(p, "/") == "" {
			res.addError("Empty path not allowed", file)
			continue
		}
		if hasParentSegment(p) {
			res.addError("Not found", file)
			continue
		}
		full, ok := s.SafeJoin(p)
		if !ok {
			res.addError("Not found", file)
			continue
		}
		// Checked after normalization so "c1/." or "c1//" cannot name a company root.
		if s.CompanyPrefixed && !s.belowCompanyRoot(full) {
			res.addError("Not found", file)
			continue
		}
		// Refuse paths that normalize to the root itself (for example "a/..").
		if filepath.Clean(full) == filepath.Clean(s.Root) {
			res.addError("Empty path not allowed", file)
			continue
		}
		st, err := os.Stat(full)
		if err != nil {
			res.addError("Not found", file)
			continue
		}
		switch {
		case st.Mode().IsRegular():
			err = os.Remove(full)
		case st.IsDir():
			if lst, lerr := os.Lstat(full); lerr == nil && lst.Mode()&os.ModeSymlink != 0 {
				res.addError("Cannot call rmtree on a symbolic link", file)
				continue
			}
			err = os.RemoveAll(full)
		default:
			res.addError("Not a file or folder", file)
			continue
		}
		if err != nil {
			res.addError(errorMessage(err, full), file)
			continue
		}
		res.addDeleted(file, p)
	}
	return res
}

func errorMessage(err error, full string) string {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return capitalize(errno.Error())
	}
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		err = pe.Err
	}
	return strings.ReplaceAll(err.Error(), full, "")
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// UnquotePlus decodes %XX escapes and '+' like Python urllib.parse.unquote_plus, leaving bad escapes intact.
func UnquotePlus(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '+':
			b = append(b, ' ')
		case c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]):
			b = append(b, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
		default:
			b = append(b, c)
		}
	}
	return strings.ToValidUTF8(string(b), "\uFFFD")
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}
