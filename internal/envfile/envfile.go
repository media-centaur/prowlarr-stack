// Package envfile reads and writes .env, the file that holds the answers and
// the values derived from them. Docker Compose, systemd-run scripts and this
// program all read it, so a value is written in the form each of them takes
// literally: bare, single-quoted, or double-quoted with escapes.
//
// A key that is absent has never been answered. A key that is present and
// empty was answered with "no".
package envfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// File is the content of one .env file. Comments and unknown keys survive.
type File struct {
	path  string
	lines []string
}

// Load reads path. A missing file is an empty one.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &File{path: path}, nil
	}
	if err != nil {
		return nil, err
	}
	f := &File{path: path}
	if text := strings.TrimRight(string(data), "\n"); text != "" {
		f.lines = strings.Split(text, "\n")
	}
	return f, nil
}

func (f *File) index(key string) int {
	for i := len(f.lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(f.lines[i], key+"=") {
			return i
		}
	}
	return -1
}

// Get returns the value of key, or "" when it is absent or empty.
func (f *File) Get(key string) string {
	i := f.index(key)
	if i < 0 {
		return ""
	}
	return unquote(strings.TrimSpace(f.lines[i][len(key)+1:]))
}

// Has reports whether key is present, whatever its value.
func (f *File) Has(key string) bool { return f.index(key) >= 0 }

// Set gives key a value, in place when it is already present.
func (f *File) Set(key, value string) {
	line := key + "=" + quote(value)
	if i := f.index(key); i >= 0 {
		f.lines[i] = line
		return
	}
	f.lines = append(f.lines, line)
}

// Unset removes key.
func (f *File) Unset(key string) {
	kept := f.lines[:0:0]
	for _, line := range f.lines {
		if !strings.HasPrefix(line, key+"=") {
			kept = append(kept, line)
		}
	}
	f.lines = kept
}

// Keys lists every key present.
func (f *File) Keys() []string {
	var keys []string
	for _, line := range f.lines {
		if k, _, ok := strings.Cut(line, "="); ok && keyPattern.MatchString(k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// Clone returns an independent copy, so that a change can be abandoned.
func (f *File) Clone() *File {
	return &File{path: f.path, lines: append([]string(nil), f.lines...)}
}

// Save replaces the file atomically. It holds secrets, so only its owner may
// read it.
func (f *File) Save() error {
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".env.tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	text := strings.Join(f.lines, "\n")
	if text != "" {
		text += "\n"
	}
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.path)
}

var (
	keyPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	barePattern = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]*$`)
)

func quote(value string) string {
	switch {
	case barePattern.MatchString(value):
		return value
	case !strings.Contains(value, "'"):
		return "'" + value + "'"
	default:
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`).Replace(value) + `"`
	}
}

func unquote(value string) string {
	if len(value) < 2 || value[0] != value[len(value)-1] {
		return value
	}
	inner := value[1 : len(value)-1]
	switch value[0] {
	case '\'':
		return inner
	case '"':
		return strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`).Replace(inner)
	}
	return value
}

// Equal reports whether both files say the same.
func (f *File) Equal(other *File) bool { return slices.Equal(f.lines, other.lines) }
