package config

import (
	"maps"
	"strings"
	"testing"
)

func TestParseDotenv(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want map[string]string
	}{
		{"empty file", "", map[string]string{}},
		{"plain", "APP_ENV=local\nHTTP_ADDR=:8080\n", map[string]string{"APP_ENV": "local", "HTTP_ADDR": ":8080"}},
		{"comments and blank lines", "# local settings\n\n  # indented comment\nA=1\n", map[string]string{"A": "1"}},
		{"empty value", "A=\nB=  \n", map[string]string{"A": "", "B": ""}},
		{"export prefix", "export A=1\n", map[string]string{"A": "1"}},
		{"spaces around the equals sign", "A = 1\n", map[string]string{"A": "1"}},
		{"value containing equals signs", "KEY=aGVsbG8gd29ybGQ=\n", map[string]string{"KEY": "aGVsbG8gd29ybGQ="}},
		{"trailing comment", "A=1 # one\n", map[string]string{"A": "1"}},
		{"comment after an empty value", "A= # nothing yet\n", map[string]string{"A": ""}},
		{"hash without a space is part of the value", "URL=http://localhost:3000/#top\n", map[string]string{"URL": "http://localhost:3000/#top"}},
		{"double quotes keep spaces and hashes", `A="two words # not a comment" # comment` + "\n", map[string]string{"A": "two words # not a comment"}},
		{"double quote escapes", `A="line one\nline \"two\"\\"` + "\n", map[string]string{"A": "line one\nline \"two\"\\"}},
		{"single quotes are literal", `A='C:\new # dir'` + "\n", map[string]string{"A": `C:\new # dir`}},
		{"last assignment wins", "A=1\nA=2\n", map[string]string{"A": "2"}},
		{"windows line endings", "A=1\r\nB=2\r\n", map[string]string{"A": "1", "B": "2"}},
		{"byte order mark", "\ufeffA=1\n", map[string]string{"A": "1"}},
		{"no final newline", "A=1", map[string]string{"A": "1"}},
		{"variables are not expanded", "A=$HOME ${B}\n", map[string]string{"A": "$HOME ${B}"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseDotenv(strings.NewReader(tt.in))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseDotenvRejectsMalformedLines(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr string
	}{
		{"no equals sign", "A=1\njust some words\n", "line 2: expected NAME=value"},
		{"empty name", "=1\n", "line 1: expected NAME=value"},
		{"name starting with a digit", "1A=1\n", "line 1: expected NAME=value"},
		{"name with a dash", "MY-VAR=1\n", "line 1: expected NAME=value"},
		{"unterminated double quote", `A="oops` + "\n", "line 1: A: missing closing double quote"},
		{"double quote ending in a backslash", `A="oops\`, "line 1: A: missing closing double quote"},
		{"unterminated single quote", "A='oops\n", "line 1: A: missing closing single quote"},
		{"text after a closing quote", `A="one" two` + "\n", "line 1: A: unexpected text after the closing quote"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseDotenv(strings.NewReader(tt.in))
			if err == nil || err.Error() != tt.wantErr {
				t.Errorf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
