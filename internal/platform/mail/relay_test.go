package mail

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRelay is a tiny in-process SMTP server: enough of RFC 5321 to accept one
// message per connection, with optional STARTTLS and AUTH PLAIN.
type fakeRelay struct {
	Addr string

	tlsConfig  *tls.Config // STARTTLS is offered when set
	username   string      // AUTH PLAIN is offered, and required, when set
	password   string
	rejectRcpt string // this recipient is refused with a 550
	silent     bool   // accept connections but never say a word

	mu                sync.Mutex
	received          []relayedMessage
	plainTextAuthSeen bool
}

type relayedMessage struct {
	From          string
	To            string
	Data          string
	Encrypted     bool
	Authenticated bool
}

func startRelay(t *testing.T, relay *fakeRelay) *fakeRelay {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	relay.Addr = ln.Addr().String()
	var sessions sync.WaitGroup
	done := make(chan struct{})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			sessions.Go(func() {
				defer func() { _ = conn.Close() }()
				if relay.silent {
					<-done
					return
				}
				_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
				relay.serve(conn)
			})
		}
	}()
	t.Cleanup(func() {
		close(done)
		_ = ln.Close()
		sessions.Wait()
	})
	return relay
}

func (r *fakeRelay) messages() []relayedMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]relayedMessage(nil), r.received...)
}

func (r *fakeRelay) sawPlainTextAuth() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.plainTextAuthSeen
}

func (r *fakeRelay) serve(conn net.Conn) {
	tp := textproto.NewConn(conn)
	var msg relayedMessage
	reply := func(format string, args ...any) { _ = tp.PrintfLine(format, args...) }

	reply("220 relay.test ESMTP")
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO":
			lines := []string{"relay.test"}
			if r.tlsConfig != nil && !msg.Encrypted {
				lines = append(lines, "STARTTLS")
			}
			if r.username != "" {
				lines = append(lines, "AUTH PLAIN")
			}
			for i, l := range lines {
				sep := "-"
				if i == len(lines)-1 {
					sep = " "
				}
				reply("250%s%s", sep, l)
			}
		case "STARTTLS":
			if r.tlsConfig == nil {
				reply("502 5.5.1 not offered")
				continue
			}
			reply("220 2.0.0 ready")
			secured := tls.Server(conn, r.tlsConfig)
			if err := secured.Handshake(); err != nil {
				return
			}
			conn, tp = secured, textproto.NewConn(secured)
			msg.Encrypted = true
		case "AUTH":
			if !msg.Encrypted {
				r.mu.Lock()
				r.plainTextAuthSeen = true
				r.mu.Unlock()
			}
			mechanism, credentials, _ := strings.Cut(arg, " ")
			decoded, _ := base64.StdEncoding.DecodeString(credentials)
			if mechanism != "PLAIN" || string(decoded) != "\x00"+r.username+"\x00"+r.password {
				reply("535 5.7.8 authentication failed")
				continue
			}
			msg.Authenticated = true
			reply("235 2.7.0 authenticated")
		case "MAIL":
			if r.username != "" && !msg.Authenticated {
				reply("530 5.7.0 authentication required")
				continue
			}
			msg.From = envelopeAddress(arg)
			reply("250 2.1.0 ok")
		case "RCPT":
			to := envelopeAddress(arg)
			if to == r.rejectRcpt {
				reply("550 5.1.1 no such mailbox")
				continue
			}
			msg.To = to
			reply("250 2.1.5 ok")
		case "DATA":
			reply("354 end with <CRLF>.<CRLF>")
			// Read the raw lines (textproto's DotReader would rewrite the line
			// endings) so tests see exactly what crossed the wire.
			var data strings.Builder
			for {
				line, err := tp.R.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(line, ".")) // undo dot-stuffing
			}
			msg.Data = data.String()
			r.mu.Lock()
			r.received = append(r.received, msg)
			r.mu.Unlock()
			reply("250 2.0.0 queued")
		case "QUIT":
			reply("221 2.0.0 bye")
			return
		default:
			reply("502 5.5.1 command not implemented")
		}
	}
}

// envelopeAddress extracts the address from "FROM:<a@b> BODY=8BITMIME".
func envelopeAddress(arg string) string {
	start, end := strings.IndexByte(arg, '<'), strings.IndexByte(arg, '>')
	if start < 0 || end < start {
		return ""
	}
	return arg[start+1 : end]
}

// relayCertificate returns a server TLS configuration with a self-signed
// certificate for 127.0.0.1, and the pool a client needs to trust it.
func relayCertificate(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "relay.test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, pool
}
