package httpx

import (
	"io"
	"net/http"
)

// recorder wraps the ResponseWriter to remember the status and size of the response:
// the access log reports them, and WriteProblem must know whether a response has
// already begun. It stays transparent to streaming: Flush is passed through and
// Unwrap lets http.ResponseController reach the connection.
type recorder struct {
	http.ResponseWriter
	status int // 0 until the response has begun
	bytes  int64
}

func (w *recorder) WriteHeader(status int) {
	// Informational responses (1xx) may precede the real one.
	if w.status == 0 && status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *recorder) Write(p []byte) (int, error) {
	w.begin()
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}

// ReadFrom keeps the server's fast path for copying files into the response.
func (w *recorder) ReadFrom(src io.Reader) (int64, error) {
	w.begin()
	n, err := io.Copy(w.ResponseWriter, src)
	w.bytes += n
	return n, err
}

func (w *recorder) Flush() {
	w.begin()
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// begin notes the implicit 200 of a response that starts without WriteHeader.
func (w *recorder) begin() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
}

// started reports whether any part of the response has been sent.
func (w *recorder) started() bool { return w.status != 0 }
