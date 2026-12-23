package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// DefaultSMTPTimeout bounds one delivery, from connecting to the final reply.
const DefaultSMTPTimeout = 30 * time.Second

// SMTPConfig configures the SMTP driver.
type SMTPConfig struct {
	// Addr is the relay as host:port, for example "127.0.0.1:1025" for Mailpit
	// or "smtp.example.com:587".
	Addr string
	// From is the sender address, optionally with a display name:
	// "Alder Motor Auctions <no-reply@alder.example>".
	From string
	// ReplyTo, when set, is where replies should go.
	ReplyTo string
	// Username and Password enable PLAIN authentication. Credentials are only
	// ever sent over TLS, or to a relay on this machine.
	Username string
	Password string
	// StartTLS requires the connection to be upgraded with STARTTLS and the
	// relay's certificate to verify. Leave it off only for a local capture
	// server such as Mailpit.
	StartTLS bool
	// TLSConfig overrides the TLS settings, for example to trust a private CA.
	// ServerName defaults to the host in Addr.
	TLSConfig *tls.Config
	// LocalName is the name given in EHLO; "localhost" when empty.
	LocalName string
	// Timeout bounds one delivery; DefaultSMTPTimeout when zero.
	Timeout time.Duration
}

// SMTP delivers email through an SMTP relay using only the standard library. It
// opens one connection per message, which suits transactional volumes.
type SMTP struct {
	addr      string
	host      string
	from      *netmail.Address
	replyTo   *netmail.Address
	auth      smtp.Auth
	startTLS  bool
	tlsConfig *tls.Config
	localName string
	timeout   time.Duration
}

// NewSMTP validates cfg and returns the driver. It does not connect.
func NewSMTP(cfg SMTPConfig) (*SMTP, error) {
	host, _, err := net.SplitHostPort(cfg.Addr)
	if err != nil || host == "" {
		return nil, fmt.Errorf("mail: SMTP address %q must be host:port", cfg.Addr)
	}
	from, err := netmail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("mail: SMTP sender address %q: %w", cfg.From, err)
	}
	s := &SMTP{
		addr:      cfg.Addr,
		host:      host,
		from:      from,
		startTLS:  cfg.StartTLS,
		localName: cfg.LocalName,
		timeout:   cfg.Timeout,
	}
	if cfg.ReplyTo != "" {
		if s.replyTo, err = netmail.ParseAddress(cfg.ReplyTo); err != nil {
			return nil, fmt.Errorf("mail: SMTP reply-to address %q: %w", cfg.ReplyTo, err)
		}
	}
	if cfg.Username != "" {
		if !cfg.StartTLS && !isLoopback(host) {
			return nil, errors.New("mail: SMTP credentials need StartTLS unless the relay is on this machine")
		}
		s.auth = smtp.PlainAuth("", cfg.Username, cfg.Password, host)
	}
	if cfg.StartTLS {
		s.tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		if cfg.TLSConfig != nil {
			s.tlsConfig = cfg.TLSConfig.Clone()
		}
		if s.tlsConfig.ServerName == "" {
			s.tlsConfig.ServerName = host
		}
	}
	if s.localName == "" {
		s.localName = "localhost"
	}
	if s.timeout <= 0 {
		s.timeout = DefaultSMTPTimeout
	}
	return s, nil
}

func (s *SMTP) Name() string { return DriverSMTP }

// Send delivers m and returns its Message-ID, the only identifier SMTP gives a
// message. An error wrapping a *textproto.Error carries the relay's reply.
func (s *SMTP) Send(ctx context.Context, m Message) (string, error) {
	to, err := m.sendable()
	if err != nil {
		return "", err
	}
	messageID := "<" + uuid.NewString() + "@" + domainOf(s.from.Address) + ">"
	body, err := s.compose(m, to, messageID, time.Now())
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return "", fmt.Errorf("mail: connecting to %s: %w", s.addr, err)
	}
	defer func() { _ = conn.Close() }()
	// net/smtp knows nothing of contexts: the deadline bounds every read and
	// write, and pulling it forward interrupts them if ctx ends early.
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	if err := s.transact(conn, to.Address, body); err != nil {
		return "", fmt.Errorf("mail: sending via %s: %w", s.addr, interrupted(ctx, err))
	}
	return messageID, nil
}

// interrupted names the real cause of an I/O timeout. The only deadline on the
// connection is the context's, pulled forward on cancellation, and the network
// poller can report it a moment before the context itself does.
func interrupted(ctx context.Context, err error) error {
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		return err
	}
	cause := ctx.Err()
	if cause == nil {
		cause = context.DeadlineExceeded
	}
	return fmt.Errorf("%w (%v)", cause, err)
}

// transact runs one SMTP session on conn.
func (s *SMTP) transact(conn net.Conn, recipient string, body []byte) error {
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return fmt.Errorf("greeting: %w", err)
	}
	defer func() { _ = c.Close() }()
	if err := c.Hello(s.localName); err != nil {
		return fmt.Errorf("EHLO: %w", err)
	}
	if s.startTLS {
		// Required, not opportunistic: a relay that stops offering STARTTLS must
		// not silently downgrade the connection to plain text.
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the relay does not offer STARTTLS, which this configuration requires")
		}
		if err := c.StartTLS(s.tlsConfig); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if s.auth != nil {
		if err := c.Auth(s.auth); err != nil {
			return fmt.Errorf("AUTH: %w", err)
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return fmt.Errorf("MAIL FROM: %w", err)
	}
	if err := c.Rcpt(recipient); err != nil {
		return fmt.Errorf("RCPT TO: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	// Close sends the terminating dot and reads the relay's verdict on the
	// message. Once that is positive the message is accepted, whatever happens
	// to QUIT.
	if err := w.Close(); err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	_ = c.Quit()
	return nil
}

// compose renders m as an RFC 5322 message: quoted-printable UTF-8, as a single
// text part or, when there is HTML, as multipart/alternative.
func (s *SMTP) compose(m Message, to *netmail.Address, messageID string, now time.Time) ([]byte, error) {
	var msg bytes.Buffer
	header := func(name, value string) { writeHeader(&msg, name, value) }
	header("From", s.from.String())
	header("To", to.String())
	if s.replyTo != nil {
		header("Reply-To", s.replyTo.String())
	}
	header("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", messageID)
	header("MIME-Version", "1.0")
	// Tells autoresponders not to answer a machine.
	header("Auto-Submitted", "auto-generated")

	if m.HTML == "" {
		header("Content-Type", "text/plain; charset=utf-8")
		header("Content-Transfer-Encoding", "quoted-printable")
		msg.WriteString("\r\n")
		if err := writeQuotedPrintable(&msg, m.Text); err != nil {
			return nil, err
		}
		if !bytes.HasSuffix(msg.Bytes(), []byte("\r\n")) {
			msg.WriteString("\r\n")
		}
		return msg.Bytes(), nil
	}

	parts := multipart.NewWriter(&msg)
	header("Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": parts.Boundary()}))
	msg.WriteString("\r\n")
	// Least preferred first: clients show the last alternative they can render.
	for _, part := range []struct{ contentType, content string }{
		{"text/plain; charset=utf-8", m.Text},
		{"text/html; charset=utf-8", m.HTML},
	} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.contentType},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		if err := writeQuotedPrintable(w, part.content); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	return msg.Bytes(), nil
}

func writeQuotedPrintable(w io.Writer, text string) error {
	qp := quotedprintable.NewWriter(w)
	if _, err := qp.Write([]byte(text)); err != nil {
		return err
	}
	return qp.Close()
}

// writeHeader writes one header field, folding it at spaces so that no line is
// longer than the 78 characters RFC 5322 recommends.
func writeHeader(buf *bytes.Buffer, name, value string) {
	const limit = 78
	line := name + ":"
	for _, word := range strings.Fields(value) {
		if len(line)+1+len(word) > limit && len(line) > len(name)+1 {
			buf.WriteString(line + "\r\n")
			line = ""
		}
		line += " " + word
	}
	buf.WriteString(line + "\r\n")
}

func domainOf(address string) string {
	if i := strings.LastIndexByte(address, '@'); i >= 0 {
		return address[i+1:]
	}
	return "localhost"
}

// isLoopback matches the hosts net/smtp accepts for PLAIN authentication without
// TLS, so that a configuration accepted here cannot be refused at send time.
func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
