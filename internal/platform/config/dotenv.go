package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

// readDotenvFile parses the file at path. A missing file is not an error.
func readDotenvFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	vars, err := parseDotenv(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return vars, nil
}

// parseDotenv reads KEY=VALUE lines.
//
// Blank lines and lines starting with # are skipped and a leading "export " is
// allowed. A value may be unquoted (surrounding space trimmed, " #" starts a
// comment), single-quoted (taken literally) or double-quoted (with \n, \r, \t, \"
// and \\ escapes). Values are never expanded and cannot span lines.
func parseDotenv(r io.Reader) (map[string]string, error) {
	vars := make(map[string]string)
	scanner := bufio.NewScanner(r)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		text = strings.TrimSpace(strings.TrimPrefix(text, "export "))
		key, raw, found := strings.Cut(text, "=")
		key = strings.TrimSpace(key)
		if !found || !isEnvName(key) {
			return nil, fmt.Errorf("line %d: expected NAME=value", line)
		}
		value, err := dotenvValue(raw)
		if err != nil {
			return nil, fmt.Errorf("line %d: %s: %w", line, key, err)
		}
		vars[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return vars, nil
}

// dotenvValue interprets the text after the equals sign.
func dotenvValue(raw string) (string, error) {
	switch quoted := strings.TrimSpace(raw); {
	case strings.HasPrefix(quoted, `'`):
		end := strings.IndexByte(quoted[1:], '\'')
		if end < 0 {
			return "", errors.New("missing closing single quote")
		}
		return quoted[1 : 1+end], afterQuote(quoted[2+end:])
	case strings.HasPrefix(quoted, `"`):
		return doubleQuoted(quoted[1:])
	}
	// A comment needs whitespace before the #, so that URLs with fragments survive.
	// The search runs on the untrimmed text because "NAME= # note" is an empty value.
	for i := 0; i+1 < len(raw); i++ {
		if (raw[i] == ' ' || raw[i] == '\t') && raw[i+1] == '#' {
			raw = raw[:i]
			break
		}
	}
	return strings.TrimSpace(raw), nil
}

// doubleQuoted reads a value whose opening quote has been consumed.
func doubleQuoted(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '"':
			return b.String(), afterQuote(s[i+1:])
		case '\\':
			i++
			if i == len(s) {
				return "", errors.New("missing closing double quote")
			}
			b.WriteByte(unescape(s[i]))
		default:
			b.WriteByte(c)
		}
	}
	return "", errors.New("missing closing double quote")
}

func unescape(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	}
	return c
}

// afterQuote accepts only whitespace or a comment after a closing quote.
func afterQuote(rest string) error {
	rest = strings.TrimSpace(rest)
	if rest == "" || strings.HasPrefix(rest, "#") {
		return nil
	}
	return errors.New("unexpected text after the closing quote")
}

func isEnvName(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		letter := c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}
