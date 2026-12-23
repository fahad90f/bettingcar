package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// Outcomes of a scan, as stored in media_assets.scan_status. A fourth value of
// that column, "error", is not an outcome: it records that no scan took place.
const (
	ScanClean = "clean"
	// ScanInfected means the scanner named something in the file.
	ScanInfected = "infected"
	// ScanSkippedLocal means no scanner looked at the file. Only the two local
	// drivers report it; it lets a development machine use its uploads without
	// ever calling an unscanned file clean.
	ScanSkippedLocal = "skipped_local"
)

// ScanResult is what a scanner found.
type ScanResult struct {
	// Status is ScanClean, ScanInfected or ScanSkippedLocal.
	Status string
	// Signature names what was found in an infected file.
	Signature string
}

// Scanner checks a file for malware. Scan reads r, which need not be read to its
// end, and returns what it found. An error means the file was not scanned (the
// scanner is unreachable, refused the file or did not answer in time) and says
// nothing about the file: the caller must not treat it as clean.
type Scanner interface {
	Scan(ctx context.Context, r io.Reader) (ScanResult, error)
	// Engine names the scanner for media_assets.scan_engine.
	Engine() string
}

// NewScanner returns the scanner the configuration selects: clamd over TCP, the
// local stub that knows only the EICAR test file, or none.
//
// config.Validate already refuses anything but ClamAV in staging and production.
// The check is repeated here so that this package cannot hand out a scanner that
// skips files where real uploads arrive, whoever built the configuration.
func NewScanner(cfg config.Config) (Scanner, error) {
	deployed := cfg.Env == config.EnvStaging || cfg.Env == config.EnvProduction
	switch cfg.Scanner {
	case config.ScannerClamAV:
		if cfg.ClamAVAddr == "" {
			return nil, errors.New("media: the clamav scanner needs CLAMAV_ADDR")
		}
		return &clamAV{addr: cfg.ClamAVAddr}, nil
	case config.ScannerSignatureStub, config.ScannerNone:
		if deployed {
			return nil, fmt.Errorf("media: the %s scanner scans nothing and is refused when APP_ENV is %s", cfg.Scanner, cfg.Env)
		}
		if cfg.Scanner == config.ScannerNone {
			return noScanner{}, nil
		}
		return signatureStub{}, nil
	}
	return nil, fmt.Errorf("media: unknown scanner %q", cfg.Scanner)
}

// unavailableScanner stands in when no scanner could be built. Every scan fails,
// so files stay in quarantine instead of passing unchecked.
type unavailableScanner struct{ reason error }

func (u unavailableScanner) Scan(context.Context, io.Reader) (ScanResult, error) {
	return ScanResult{}, u.reason
}

func (unavailableScanner) Engine() string { return "unavailable" }

// noScanner is SCANNER=none: nothing is looked at and nothing is called clean.
type noScanner struct{}

func (noScanner) Scan(context.Context, io.Reader) (ScanResult, error) {
	return ScanResult{Status: ScanSkippedLocal}, nil
}

func (noScanner) Engine() string { return config.ScannerNone }

// signatureStub is SCANNER=signature-stub, for local development. It finds
// exactly one thing, the EICAR anti-virus test string, so that the path an
// infected file takes can be walked without a scanner. The string is found
// anywhere in the file, which lets a test put it inside a PDF that the upload
// checks accept. Every other file is ScanSkippedLocal, never ScanClean.
type signatureStub struct{}

func (signatureStub) Engine() string { return config.ScannerSignatureStub }

func (signatureStub) Scan(ctx context.Context, r io.Reader) (ScanResult, error) {
	needle := eicarSignature()
	// A window that keeps the end of the previous block finds a signature that
	// straddles two reads.
	buf := make([]byte, 0, 64<<10)
	block := make([]byte, 32<<10)
	for {
		if err := ctx.Err(); err != nil {
			return ScanResult{}, err
		}
		n, err := r.Read(block)
		buf = append(buf, block[:n]...)
		if bytes.Contains(buf, needle) {
			return ScanResult{Status: ScanInfected, Signature: "Eicar-Test-Signature"}, nil
		}
		if keep := len(needle) - 1; len(buf) > keep {
			buf = append(buf[:0], buf[len(buf)-keep:]...)
		}
		if errors.Is(err, io.EOF) {
			return ScanResult{Status: ScanSkippedLocal}, nil
		}
		if err != nil {
			return ScanResult{}, fmt.Errorf("media: reading the file to scan: %w", err)
		}
	}
}

// eicarSignature returns the 68 bytes of the EICAR test file. They are joined at
// run time: written out whole, this source file and every binary built from it
// would themselves be reported by anti-virus software.
func eicarSignature() []byte {
	return []byte(strings.Join([]string{`X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR`, `STANDARD`, `ANTIVIRUS`, `TEST`, `FILE!$H+H*`}, "-"))
}

const (
	clamDialTimeout = 5 * time.Second
	// clamScanTimeout bounds one scan, connection to verdict.
	clamScanTimeout = 90 * time.Second
	// clamChunkSize is the size of the pieces a file is sent in.
	clamChunkSize = 64 << 10
	// clamMaxReply bounds the verdict line.
	clamMaxReply = 4 << 10
)

// clamAV scans with a clamd daemon through its INSTREAM command: the file is
// sent over the connection in length-prefixed chunks, so the daemon needs no
// access to storage and nothing is written to its disk.
type clamAV struct {
	addr string
}

func (*clamAV) Engine() string { return config.ScannerClamAV }

func (c *clamAV) Scan(ctx context.Context, r io.Reader) (ScanResult, error) {
	ctx, cancel := context.WithTimeout(ctx, clamScanTimeout)
	defer cancel()

	dialer := net.Dialer{Timeout: clamDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return ScanResult{}, fmt.Errorf("media: reaching the scanner: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// The end of the context, by time or by cancellation, ends a blocked read or
	// write at once; the error below is then the context's own.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	reply, err := c.exchange(conn, r)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = ctxErr
		}
		return ScanResult{}, fmt.Errorf("media: scanning with clamd: %w", err)
	}
	return parseClamReply(reply)
}

// exchange sends the file and returns clamd's one-line answer.
func (c *clamAV) exchange(conn net.Conn, r io.Reader) (string, error) {
	// The "z" form of a command ends it, and its reply, with a NUL byte.
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return "", err
	}
	chunk := make([]byte, 4+clamChunkSize)
	var sendErr error
	for {
		n, err := r.Read(chunk[4:])
		if n > 0 {
			binary.BigEndian.PutUint32(chunk[:4], uint32(n))
			if _, sendErr = conn.Write(chunk[:4+n]); sendErr != nil {
				break
			}
		}
		if errors.Is(err, io.EOF) {
			// A zero-length chunk ends the stream.
			_, sendErr = conn.Write([]byte{0, 0, 0, 0})
			break
		}
		if err != nil {
			return "", fmt.Errorf("reading the file: %w", err)
		}
	}
	// clamd stops reading when a file exceeds its limit and says why. Its
	// answer is worth more than the write error that followed.
	reply, readErr := bufio.NewReader(io.LimitReader(conn, clamMaxReply)).ReadString(0)
	if readErr != nil {
		if sendErr != nil {
			return "", sendErr
		}
		return "", fmt.Errorf("reading the verdict: %w", readErr)
	}
	return strings.TrimRight(reply, "\x00"), nil
}

// parseClamReply reads "stream: OK", "stream: <name> FOUND" or an error line.
func parseClamReply(reply string) (ScanResult, error) {
	verdict := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(reply), "stream:"))
	switch {
	case verdict == "OK":
		return ScanResult{Status: ScanClean}, nil
	case strings.HasSuffix(verdict, " FOUND"):
		return ScanResult{Status: ScanInfected, Signature: strings.TrimSuffix(verdict, " FOUND")}, nil
	}
	// Anything else is clamd declining: a size limit, a timeout, a bad command.
	// The text is clamd's own and names no part of the file.
	return ScanResult{}, fmt.Errorf("media: clamd did not scan the file: %q", truncate(verdict, 200))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
