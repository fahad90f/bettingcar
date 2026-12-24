package seed

import (
	"bytes"
	"fmt"
	"strings"
)

// demoPDF writes a one-page A4 document of plain text lines. The private
// documents of the demo (identity cards, registration books, inspection reports)
// are such pages: each says in its first line that it is not a real document, so
// that nobody who opens one is misled.
func demoPDF(title string, lines ...string) []byte {
	var page strings.Builder
	page.WriteString("BT\n/F1 16 Tf\n56 780 Td\n")
	fmt.Fprintf(&page, "(%s) Tj\n/F1 11 Tf\n0 -12 Td\n", escapePDF(title))
	for _, line := range lines {
		fmt.Fprintf(&page, "0 -18 Td\n(%s) Tj\n", escapePDF(line))
	}
	page.WriteString("ET\n")

	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", page.Len(), page.String()),
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	table := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, table)
	return out.Bytes()
}

// escapePDF writes text as the content of a PDF string literal. The demo
// documents are written in ASCII; anything else becomes a question mark rather
// than a wrong letter.
func escapePDF(text string) string {
	var out strings.Builder
	for _, r := range text {
		switch {
		case r == '(' || r == ')' || r == '\\':
			out.WriteByte('\\')
			out.WriteRune(r)
		case r >= ' ' && r <= '~':
			out.WriteRune(r)
		default:
			out.WriteByte('?')
		}
	}
	return out.String()
}
