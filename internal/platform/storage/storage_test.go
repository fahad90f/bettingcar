package storage

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// invalidKeys are attempts to leave the bucket, to confuse the path layer, or
// to smuggle in characters a key has no use for.
var invalidKeys = map[string]string{
	"empty":                    "",
	"parent directory":         "../secret",
	"parent in the middle":     "media/../../secret",
	"parent at the end":        "media/..",
	"current directory":        "media/./a.jpg",
	"absolute":                 "/etc/passwd",
	"trailing slash":           "media/",
	"double slash":             "media//a.jpg",
	"hidden file":              ".env",
	"hidden segment":           "media/.cache/a.jpg",
	"temporary file lookalike": "media/.tmp-0001",
	"sidecar lookalike":        "media/.a.jpg.meta",
	"backslash":                `media\..\secret`,
	"encoded traversal":        "%2e%2e/secret",
	"nul byte":                 "media/a\x00.jpg",
	"line break":               "media/a\n.jpg",
	"space":                    "media/a b.jpg",
	"non-ascii":                "media/ä.jpg",
	"query":                    "media/a.jpg?x=1",
	"drive letter":             "C:/windows",
	"segment too long":         "media/" + strings.Repeat("a", 201),
	"key too long":             strings.Repeat("abcdefgh/", 114) + "a",
}

func TestValidateKey(t *testing.T) {
	for _, key := range []string{
		"a", "media/3f0e9c1a/original", "derivatives/3f0e9c1a/w1600.webp",
		"A-Z_0-9.file.TXT", "a/b/c/d/e/f", "x..y", "media/a.", strings.Repeat("a", 200),
	} {
		if err := ValidateKey(key); err != nil {
			t.Errorf("ValidateKey(%q) = %v, want nil", key, err)
		}
	}
	for name, key := range invalidKeys {
		if err := ValidateKey(key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: ValidateKey(%q) = %v, want ErrInvalidKey", name, key, err)
		}
	}
}

func TestPresentationOfSignedDownloads(t *testing.T) {
	cases := map[string]struct {
		opts            SignOptions
		wantDisposition string
		wantType        string
	}{
		"nothing asked":          {SignOptions{}, "attachment", ""},
		"download with a name":   {SignOptions{Filename: "report.pdf"}, `attachment; filename=report.pdf`, ""},
		"name with spaces":       {SignOptions{Filename: "inspection report.pdf"}, `attachment; filename="inspection report.pdf"`, ""},
		"inline image":           {SignOptions{ContentType: "image/jpeg", Inline: true}, "inline", "image/jpeg"},
		"inline pdf with a name": {SignOptions{Filename: "book.pdf", ContentType: "application/pdf", Inline: true}, `inline; filename=book.pdf`, "application/pdf"},
		"type is canonicalised":  {SignOptions{ContentType: "Text/Plain; Charset=UTF-8", Inline: true}, "inline", "text/plain; charset=UTF-8"},
		// What could run in the visitor's browser is never displayed.
		"inline html refused":         {SignOptions{ContentType: "text/html", Inline: true}, "attachment", "text/html"},
		"inline svg refused":          {SignOptions{ContentType: "image/svg+xml", Inline: true}, "attachment", "image/svg+xml"},
		"inline without a type":       {SignOptions{Inline: true}, "attachment", ""},
		"path is stripped":            {SignOptions{Filename: "../../etc/passwd"}, `attachment; filename=passwd`, ""},
		"windows path is stripped":    {SignOptions{Filename: `C:\Users\me\scan.png`}, `attachment; filename=scan.png`, ""},
		"control characters removed":  {SignOptions{Filename: "a\r\nSet-Cookie: x=1.pdf"}, `attachment; filename="aSet-Cookie: x=1.pdf"`, ""},
		"quotes cannot break out":     {SignOptions{Filename: `a".pdf`}, `attachment; filename="a\".pdf"`, ""},
		"non-ascii uses the RFC form": {SignOptions{Filename: "Régistration.pdf"}, `attachment; filename*=utf-8''R%C3%A9gistration.pdf`, ""},
		"dot names are dropped":       {SignOptions{Filename: ".."}, "attachment", ""},
	}
	for name, c := range cases {
		got, err := present(c.opts)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.disposition != c.wantDisposition || got.contentType != c.wantType {
			t.Errorf("%s: disposition %q type %q, want %q and %q",
				name, got.disposition, got.contentType, c.wantDisposition, c.wantType)
		}
		if strings.ContainsAny(got.disposition, "\r\n") {
			t.Errorf("%s: the header value contains a line break: %q", name, got.disposition)
		}
	}
	for _, bad := range []string{"not a type", "nonsense", "text/html\r\nX-Injected: 1", "/", "text/", "/html"} {
		if _, err := present(SignOptions{ContentType: bad}); !errors.Is(err, ErrInvalidContentType) {
			t.Errorf("content type %q: err = %v, want ErrInvalidContentType", bad, err)
		}
	}
}

func TestCleanContentType(t *testing.T) {
	for in, want := range map[string]string{
		"":                         DefaultContentType,
		"  ":                       DefaultContentType,
		"image/jpeg":               "image/jpeg",
		"IMAGE/JPEG":               "image/jpeg",
		"text/plain; charset=utf8": "text/plain; charset=utf8",
	} {
		if got, err := cleanContentType(in); err != nil || got != want {
			t.Errorf("cleanContentType(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestValidateTTL(t *testing.T) {
	for _, ok := range []time.Duration{time.Millisecond, time.Minute, MaxSignedURLTTL} {
		if err := validateTTL(ok); err != nil {
			t.Errorf("validateTTL(%s) = %v", ok, err)
		}
	}
	for _, bad := range []time.Duration{0, -time.Second, MaxSignedURLTTL + time.Second, 24 * time.Hour} {
		if err := validateTTL(bad); !errors.Is(err, ErrInvalidTTL) {
			t.Errorf("validateTTL(%s) = %v, want ErrInvalidTTL", bad, err)
		}
	}
}
