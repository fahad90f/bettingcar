package media_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// fakeClamd is a clamd that speaks the INSTREAM protocol and knows one
// signature, the EICAR test file.
type fakeClamd struct {
	listener net.Listener
	// answer replaces the verdict when set.
	answer string

	mu       sync.Mutex
	received [][]byte
}

// startClamd starts a listener and returns it with its address. It is closed
// when the test ends.
func startClamd(t testing.TB) *fakeClamd {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("starting the scanner listener: %v", err)
	}
	c := &fakeClamd{listener: listener}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go c.serve(conn)
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
	})
	return c
}

func (c *fakeClamd) addr() string { return c.listener.Addr().String() }

// streams returns the files received so far.
func (c *fakeClamd) streams() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][]byte(nil), c.received...)
}

func (c *fakeClamd) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	command, err := r.ReadString(0)
	if err != nil || command != "zINSTREAM\x00" {
		_, _ = conn.Write([]byte("UNKNOWN COMMAND\x00"))
		return
	}
	var file bytes.Buffer
	for {
		var size [4]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint32(size[:])
		if n == 0 {
			break
		}
		if _, err := io.CopyN(&file, r, int64(n)); err != nil {
			return
		}
	}
	c.mu.Lock()
	c.received = append(c.received, file.Bytes())
	c.mu.Unlock()

	verdict := "stream: OK"
	switch {
	case c.answer != "":
		verdict = c.answer
	case bytes.Contains(file.Bytes(), media.EICARSignature()):
		verdict = "stream: Win.Test.EICAR_HDB-1 FOUND"
	}
	_, _ = conn.Write([]byte(verdict + "\x00"))
}

func scannerFor(t testing.TB, driver, addr string) media.Scanner {
	t.Helper()
	cfg := config.ForTest()
	cfg.Scanner, cfg.ClamAVAddr = driver, addr
	scanner, err := media.NewScanner(cfg)
	if err != nil {
		t.Fatalf("NewScanner(%s): %v", driver, err)
	}
	return scanner
}

func TestTheEICARTestFileIsWhatItShouldBe(t *testing.T) {
	t.Parallel()
	eicar := media.EICARSignature()
	if len(eicar) != 68 || !bytes.HasPrefix(eicar, []byte("X5O!P%@AP")) || !bytes.HasSuffix(eicar, []byte("TEST-FILE!$H+H*")) {
		t.Errorf("the EICAR test string is %d bytes: %q", len(eicar), eicar)
	}
}

func TestStubScannerKnowsOnlyTheEICARFile(t *testing.T) {
	t.Parallel()
	stub := scannerFor(t, config.ScannerSignatureStub, "")
	if stub.Engine() != "signature-stub" {
		t.Errorf("engine = %q", stub.Engine())
	}
	eicar := media.EICARSignature()

	// A read that returns one byte at a time splits the signature everywhere.
	infected := []io.Reader{
		bytes.NewReader(eicar),
		bytes.NewReader(pdfDocument(string(eicar))),
		bytes.NewReader(append(bytes.Repeat([]byte("x"), 70000), eicar...)),
		iotestOneByte{bytes.NewReader(append([]byte("padding "), eicar...))},
	}
	for i, file := range infected {
		result, err := stub.Scan(context.Background(), file)
		if err != nil || result.Status != media.ScanInfected || result.Signature == "" {
			t.Errorf("file %d: %+v, %v; want infected", i, result, err)
		}
	}

	// Everything else was not scanned, and is never called clean.
	for _, file := range [][]byte{nil, []byte("hello"), encodeJPEG(t, noise(64, 64)), eicar[:67], pdfDocument("an honest document")} {
		result, err := stub.Scan(context.Background(), bytes.NewReader(file))
		if err != nil || result.Status != media.ScanSkippedLocal {
			t.Errorf("%d bytes: %+v, %v; want skipped_local", len(file), result, err)
		}
	}
}

// iotestOneByte reads one byte at a time.
type iotestOneByte struct{ r io.Reader }

func (o iotestOneByte) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return o.r.Read(p[:1])
}

func TestNoScannerSkipsAndNeverCallsAFileClean(t *testing.T) {
	t.Parallel()
	none := scannerFor(t, config.ScannerNone, "")
	result, err := none.Scan(context.Background(), bytes.NewReader(media.EICARSignature()))
	if err != nil || result.Status != media.ScanSkippedLocal || none.Engine() != "none" {
		t.Errorf("none: %+v, %v, engine %q", result, err, none.Engine())
	}
}

func TestClamAVScansThroughINSTREAM(t *testing.T) {
	t.Parallel()
	clamd := startClamd(t)
	scanner := scannerFor(t, config.ScannerClamAV, clamd.addr())
	if scanner.Engine() != "clamav" {
		t.Errorf("engine = %q", scanner.Engine())
	}

	// Larger than one chunk, so the file crosses several length prefixes.
	photo := encodeJPEG(t, noise(900, 700))
	if len(photo) < 200_000 {
		t.Fatalf("the test photograph is only %d bytes", len(photo))
	}
	result, err := scanner.Scan(context.Background(), bytes.NewReader(photo))
	if err != nil || result.Status != media.ScanClean {
		t.Fatalf("a clean file: %+v, %v", result, err)
	}
	if got := clamd.streams(); len(got) != 1 || !bytes.Equal(got[0], photo) {
		t.Errorf("clamd did not receive the file byte for byte")
	}

	result, err = scanner.Scan(context.Background(), bytes.NewReader(pdfDocument(string(media.EICARSignature()))))
	if err != nil || result.Status != media.ScanInfected || result.Signature != "Win.Test.EICAR_HDB-1" {
		t.Errorf("the EICAR file: %+v, %v", result, err)
	}

	// An empty file is still a complete exchange.
	if result, err := scanner.Scan(context.Background(), bytes.NewReader(nil)); err != nil || result.Status != media.ScanClean {
		t.Errorf("an empty file: %+v, %v", result, err)
	}
}

// Whatever goes wrong with the scanner is an error, never a verdict.
func TestClamAVFailuresAreNeverAVerdict(t *testing.T) {
	t.Parallel()
	file := []byte("any file")

	t.Run("nothing listens", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := listener.Addr().String()
		_ = listener.Close()
		if result, err := scannerFor(t, config.ScannerClamAV, addr).Scan(context.Background(), bytes.NewReader(file)); err == nil {
			t.Errorf("an unreachable scanner answered %+v", result)
		}
	})
	t.Run("clamd declines", func(t *testing.T) {
		clamd := startClamd(t)
		clamd.answer = "INSTREAM size limit exceeded. ERROR"
		result, err := scannerFor(t, config.ScannerClamAV, clamd.addr()).Scan(context.Background(), bytes.NewReader(file))
		if err == nil || !strings.Contains(err.Error(), "size limit") {
			t.Errorf("a declined scan answered %+v, %v", result, err)
		}
	})
	t.Run("the connection closes without a verdict", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = listener.Close() }()
		go func() {
			if conn, err := listener.Accept(); err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(conn, 4))
				_ = conn.Close()
			}
		}()
		if result, err := scannerFor(t, config.ScannerClamAV, listener.Addr().String()).Scan(context.Background(), bytes.NewReader(file)); err == nil {
			t.Errorf("a scan without a verdict answered %+v", result)
		}
	})
	t.Run("the scan is cancelled", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = listener.Close() }()
		silent := make(chan struct{})
		defer close(silent)
		go func() {
			if conn, err := listener.Accept(); err == nil {
				<-silent // takes the file and never answers
				_ = conn.Close()
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		started := time.Now()
		_, err = scannerFor(t, config.ScannerClamAV, listener.Addr().String()).Scan(ctx, bytes.NewReader(file))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a cancelled scan returned %v", err)
		}
		if waited := time.Since(started); waited > 5*time.Second {
			t.Errorf("the scan outlived its context by %s", waited)
		}
	})
	t.Run("the file cannot be read", func(t *testing.T) {
		clamd := startClamd(t)
		broken := io.MultiReader(strings.NewReader("half a file"), errorReader{})
		if result, err := scannerFor(t, config.ScannerClamAV, clamd.addr()).Scan(context.Background(), broken); err == nil {
			t.Errorf("a file that could not be read answered %+v", result)
		}
	})
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("storage went away") }

func TestClamAVRepliesAreParsedStrictly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		reply      string
		wantStatus string
		wantSig    string
		wantErr    bool
	}{
		{"stream: OK", media.ScanClean, "", false},
		{"stream: Eicar-Signature FOUND", media.ScanInfected, "Eicar-Signature", false},
		{"stream: Win.Trojan.Agent-1 FOUND\n", media.ScanInfected, "Win.Trojan.Agent-1", false},
		{"INSTREAM size limit exceeded. ERROR", "", "", true},
		{"stream: OK FOUND?", "", "", true},
		{"OKAY", "", "", true},
		{"", "", "", true},
	}
	for _, tt := range tests {
		result, err := media.ParseClamReply(tt.reply)
		if (err != nil) != tt.wantErr || result.Status != tt.wantStatus || result.Signature != tt.wantSig {
			t.Errorf("ParseClamReply(%q) = %+v, %v", tt.reply, result, err)
		}
	}
}

// Staging and production get ClamAV or nothing: this package repeats the rule of
// config.Validate for itself.
func TestOnlyClamAVScansWhereRealUploadsArrive(t *testing.T) {
	t.Parallel()
	for _, env := range []config.Env{config.EnvStaging, config.EnvProduction} {
		for _, driver := range []string{config.ScannerSignatureStub, config.ScannerNone} {
			cfg := config.ForTest()
			cfg.Env, cfg.DemoMode, cfg.Scanner = env, false, driver
			if scanner, err := media.NewScanner(cfg); err == nil {
				t.Errorf("%s in %s gave the %s scanner; want a refusal", driver, env, scanner.Engine())
			}
			// And the configuration itself does not validate.
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "SCANNER must be clamav when APP_ENV is "+string(env)) {
				t.Errorf("config.Validate accepts SCANNER=%s in %s: %v", driver, env, err)
			}
		}
		cfg := config.ForTest()
		cfg.Env, cfg.Scanner, cfg.ClamAVAddr = env, config.ScannerClamAV, "clamav.internal:3310"
		if scanner, err := media.NewScanner(cfg); err != nil || scanner.Engine() != "clamav" {
			t.Errorf("clamav in %s: %v", env, err)
		}
	}
	cfg := config.ForTest()
	cfg.Scanner = "virustotal"
	if _, err := media.NewScanner(cfg); err == nil {
		t.Error("an unknown scanner was accepted")
	}
	cfg.Scanner, cfg.ClamAVAddr = config.ScannerClamAV, ""
	if _, err := media.NewScanner(cfg); err == nil {
		t.Error("clamav without an address was accepted")
	}
}
