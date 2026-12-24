package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func newSMTP(t *testing.T, cfg SMTPConfig) *SMTP {
	t.Helper()
	if cfg.From == "" {
		cfg.From = "Alder Motor Auctions <no-reply@alder.example>"
	}
	s, err := NewSMTP(cfg)
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}
	return s
}

func parse(t *testing.T, raw string) *netmail.Message {
	t.Helper()
	msg, err := netmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("the relay received something that is not a message: %v\n%s", err, raw)
	}
	return msg
}

func decodeQP(t *testing.T, r io.Reader) string {
	t.Helper()
	body, err := io.ReadAll(quotedprintable.NewReader(r))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestSMTPDeliversAMultipartMessageToAPlainRelay(t *testing.T) {
	relay := startRelay(t, &fakeRelay{}) // like Mailpit: no TLS, no authentication
	sender := newSMTP(t, SMTPConfig{Addr: relay.Addr, ReplyTo: "support@alder.example"})

	text := "Assalam-o-alaikum Zoë,\n\nYou have been outbid on Lot 024.\n.\nThat line was a single dot."
	html := "<p>You have been <strong>outbid</strong> on Lot 024 — bid again.</p>"
	id, err := sender.Send(context.Background(), Message{
		To:      "Zoë Khan <zoe@demo.alder.example>",
		Subject: "You have been outbid on Lot 024 — 2022 Honda Civic RS",
		Text:    text,
		HTML:    html,
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	got := relay.messages()
	if len(got) != 1 {
		t.Fatalf("the relay received %d messages, want 1", len(got))
	}
	if got[0].From != "no-reply@alder.example" || got[0].To != "zoe@demo.alder.example" {
		t.Fatalf("envelope: from %q to %q", got[0].From, got[0].To)
	}
	msg := parse(t, got[0].Data)

	decode := new(mime.WordDecoder)
	subject, err := decode.DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != "You have been outbid on Lot 024 — 2022 Honda Civic RS" {
		t.Errorf("Subject = %q (%v)", subject, err)
	}
	to, err := msg.Header.AddressList("To")
	if err != nil || len(to) != 1 || to[0].Name != "Zoë Khan" || to[0].Address != "zoe@demo.alder.example" {
		t.Errorf("To = %v (%v)", to, err)
	}
	from, err := msg.Header.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Name != "Alder Motor Auctions" || from[0].Address != "no-reply@alder.example" {
		t.Errorf("From = %v (%v)", from, err)
	}
	if msg.Header.Get("Reply-To") != "<support@alder.example>" {
		t.Errorf("Reply-To = %q", msg.Header.Get("Reply-To"))
	}
	if msg.Header.Get("Message-Id") != id || !strings.HasSuffix(id, "@alder.example>") || !strings.HasPrefix(id, "<") {
		t.Errorf("Message-ID header %q, returned id %q", msg.Header.Get("Message-Id"), id)
	}
	if date, err := msg.Header.Date(); err != nil || time.Since(date) > time.Minute {
		t.Errorf("Date = %v (%v)", date, err)
	}
	if msg.Header.Get("Mime-Version") != "1.0" || msg.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Errorf("MIME-Version %q, Auto-Submitted %q", msg.Header.Get("Mime-Version"), msg.Header.Get("Auto-Submitted"))
	}

	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("Content-Type = %q (%v)", msg.Header.Get("Content-Type"), err)
	}
	parts := multipart.NewReader(msg.Body, params["boundary"])
	wantParts := []struct{ contentType, body string }{
		{"text/plain; charset=utf-8", strings.ReplaceAll(text, "\n", "\r\n")},
		{"text/html; charset=utf-8", html},
	}
	for i, want := range wantParts {
		// NextRawPart leaves the transfer encoding alone so it can be checked.
		part, err := parts.NextRawPart()
		if err != nil {
			t.Fatalf("part %d: %v", i, err)
		}
		if part.Header.Get("Content-Type") != want.contentType ||
			part.Header.Get("Content-Transfer-Encoding") != "quoted-printable" {
			t.Errorf("part %d headers: %v", i, part.Header)
		}
		if body := decodeQP(t, part); body != want.body {
			t.Errorf("part %d body = %q, want %q", i, body, want.body)
		}
	}
	if _, err := parts.NextRawPart(); err != io.EOF {
		t.Errorf("more than two parts (err %v)", err)
	}
}

func TestSMTPTextOnlyMessageStaysWithinLineLimits(t *testing.T) {
	relay := startRelay(t, &fakeRelay{})
	sender := newSMTP(t, SMTPConfig{Addr: relay.Addr})
	longLine := strings.Repeat("Bidding closes soon. ", 20)
	subject := strings.Repeat("Reminder: payment is due for your lot. ", 5)

	if _, err := sender.Send(context.Background(), Message{
		To: "buyer@demo.alder.example", Subject: subject, Text: longLine,
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	raw := relay.messages()[0].Data
	for _, line := range strings.SplitAfter(raw, "\n") {
		if line == "" {
			continue
		}
		if !strings.HasSuffix(line, "\r\n") {
			t.Errorf("line does not end in CRLF: %q", line)
		}
		if len(line)-2 > 78 {
			t.Errorf("line of %d characters: %q", len(line)-2, line)
		}
	}
	msg := parse(t, raw)
	if got := msg.Header.Get("Subject"); got != strings.TrimSpace(subject) {
		t.Errorf("folded Subject = %q", got)
	}
	if got := msg.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if body := decodeQP(t, msg.Body); body != longLine+"\r\n" {
		t.Errorf("body = %q", body)
	}
}

func TestSMTPUsesSTARTTLSAndAuthentication(t *testing.T) {
	serverTLS, roots := relayCertificate(t)
	relay := startRelay(t, &fakeRelay{tlsConfig: serverTLS, username: "apikey", password: "s3cret"})
	sender := newSMTP(t, SMTPConfig{
		Addr: relay.Addr, StartTLS: true, Username: "apikey", Password: "s3cret",
		TLSConfig: &tls.Config{RootCAs: roots},
	})

	if _, err := sender.Send(context.Background(), Message{
		To: "buyer@demo.alder.example", Subject: "Hello", Text: "Hello",
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	got := relay.messages()
	if len(got) != 1 || !got[0].Encrypted || !got[0].Authenticated {
		t.Fatalf("relay received %+v; want one encrypted, authenticated message", got)
	}
	if relay.sawPlainTextAuth() {
		t.Fatal("credentials crossed the wire before TLS")
	}
}

func TestSMTPRefusesToDowngradeWhenSTARTTLSIsMissing(t *testing.T) {
	relay := startRelay(t, &fakeRelay{username: "apikey", password: "s3cret"}) // offers AUTH but no STARTTLS
	sender := newSMTP(t, SMTPConfig{Addr: relay.Addr, StartTLS: true, Username: "apikey", Password: "s3cret"})

	_, err := sender.Send(context.Background(), Message{To: "buyer@demo.alder.example", Subject: "Hello", Text: "Hello"})
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("err = %v, want a refusal that mentions STARTTLS", err)
	}
	if len(relay.messages()) != 0 || relay.sawPlainTextAuth() {
		t.Fatal("the message or the credentials were sent in plain text")
	}
}

func TestSMTPRejectsAnUntrustedCertificate(t *testing.T) {
	serverTLS, _ := relayCertificate(t)
	relay := startRelay(t, &fakeRelay{tlsConfig: serverTLS})
	sender := newSMTP(t, SMTPConfig{Addr: relay.Addr, StartTLS: true}) // system roots do not know the relay

	_, err := sender.Send(context.Background(), Message{To: "buyer@demo.alder.example", Subject: "Hello", Text: "Hello"})
	if err == nil {
		t.Fatal("a certificate from an unknown authority was accepted")
	}
	if len(relay.messages()) != 0 {
		t.Fatal("the message was sent over an unverified connection")
	}
}

func TestSMTPReportsRelayRejections(t *testing.T) {
	serverTLS, roots := relayCertificate(t)
	relay := startRelay(t, &fakeRelay{
		tlsConfig: serverTLS, username: "apikey", password: "s3cret", rejectRcpt: "gone@demo.alder.example",
	})
	message := Message{To: "gone@demo.alder.example", Subject: "Hello", Text: "Hello"}

	t.Run("unknown mailbox", func(t *testing.T) {
		sender := newSMTP(t, SMTPConfig{
			Addr: relay.Addr, StartTLS: true, Username: "apikey", Password: "s3cret",
			TLSConfig: &tls.Config{RootCAs: roots},
		})
		_, err := sender.Send(context.Background(), message)
		var reply *textproto.Error
		if !errors.As(err, &reply) || reply.Code != 550 {
			t.Fatalf("err = %v, want the relay's 550 reply", err)
		}
		if !IsPermanent(err) {
			t.Fatal("a 5xx reply should be permanent")
		}
	})
	t.Run("wrong password", func(t *testing.T) {
		sender := newSMTP(t, SMTPConfig{
			Addr: relay.Addr, StartTLS: true, Username: "apikey", Password: "wrong",
			TLSConfig: &tls.Config{RootCAs: roots},
		})
		_, err := sender.Send(context.Background(), message)
		var reply *textproto.Error
		if !errors.As(err, &reply) || reply.Code != 535 {
			t.Fatalf("err = %v, want the relay's 535 reply", err)
		}
	})
	if len(relay.messages()) != 0 {
		t.Fatal("a rejected message was accepted")
	}
}

func TestSMTPGivesUpOnAnUnresponsiveRelay(t *testing.T) {
	relay := startRelay(t, &fakeRelay{silent: true})

	t.Run("configured timeout", func(t *testing.T) {
		sender := newSMTP(t, SMTPConfig{Addr: relay.Addr, Timeout: 100 * time.Millisecond})
		started := time.Now()
		_, err := sender.Send(context.Background(), Message{To: "a@demo.alder.example", Subject: "Hello", Text: "Hello"})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want a deadline error", err)
		}
		if elapsed := time.Since(started); elapsed > 3*time.Second {
			t.Fatalf("Send took %s with a 100ms timeout", elapsed)
		}
		if IsPermanent(err) {
			t.Fatal("a timeout is worth retrying")
		}
	})
	t.Run("cancelled context", func(t *testing.T) {
		sender := newSMTP(t, SMTPConfig{Addr: relay.Addr})
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		started := time.Now()
		_, err := sender.Send(ctx, Message{To: "a@demo.alder.example", Subject: "Hello", Text: "Hello"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if elapsed := time.Since(started); elapsed > 3*time.Second {
			t.Fatalf("Send took %s after cancellation", elapsed)
		}
	})
}

func TestSMTPReportsAnUnreachableRelay(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	sender := newSMTP(t, SMTPConfig{Addr: addr})
	if _, err := sender.Send(context.Background(), Message{To: "a@demo.alder.example", Subject: "Hello", Text: "Hello"}); err == nil {
		t.Fatal("Send to a closed port succeeded")
	}
}

func TestSMTPRefusesHeaderInjection(t *testing.T) {
	relay := startRelay(t, &fakeRelay{})
	sender := newSMTP(t, SMTPConfig{Addr: relay.Addr})
	for name, m := range map[string]Message{
		"line break in recipient": {To: "a@demo.alder.example\r\nBcc: victim@example.com", Subject: "Hello", Text: "Hello"},
		"line break in subject":   {To: "a@demo.alder.example", Subject: "Hello\r\nBcc: victim@example.com", Text: "Hello"},
		"two recipients":          {To: "a@demo.alder.example, b@demo.alder.example", Subject: "Hello", Text: "Hello"},
		"no recipient":            {Subject: "Hello", Text: "Hello"},
		"no subject":              {To: "a@demo.alder.example", Text: "Hello"},
		"no body":                 {To: "a@demo.alder.example", Subject: "Hello"},
	} {
		if _, err := sender.Send(context.Background(), m); !errors.Is(err, ErrInvalidMessage) {
			t.Errorf("%s: err = %v, want ErrInvalidMessage", name, err)
		}
	}
	if n := len(relay.messages()); n != 0 {
		t.Fatalf("%d invalid messages reached the relay", n)
	}
}

func TestNewSMTPValidatesItsConfiguration(t *testing.T) {
	valid := SMTPConfig{Addr: "smtp.example.com:587", From: "no-reply@alder.example", StartTLS: true, Username: "u", Password: "p"}
	if _, err := NewSMTP(valid); err != nil {
		t.Fatalf("a valid configuration was rejected: %v", err)
	}
	local := SMTPConfig{Addr: "127.0.0.1:1025", From: "no-reply@alder.example", Username: "u", Password: "p"}
	if _, err := NewSMTP(local); err != nil {
		t.Fatalf("credentials for a relay on this machine were rejected: %v", err)
	}
	for name, change := range map[string]func(c *SMTPConfig){
		"address without port":       func(c *SMTPConfig) { c.Addr = "smtp.example.com" },
		"empty address":              func(c *SMTPConfig) { c.Addr = "" },
		"malformed sender":           func(c *SMTPConfig) { c.From = "not an address" },
		"malformed reply-to":         func(c *SMTPConfig) { c.ReplyTo = "nope" },
		"credentials without TLS":    func(c *SMTPConfig) { c.StartTLS = false },
		"empty sender":               func(c *SMTPConfig) { c.From = "" },
		"address with an empty host": func(c *SMTPConfig) { c.Addr = ":587" },
	} {
		cfg := valid
		change(&cfg)
		if _, err := NewSMTP(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestNewSenderChoosesTheDriverByName(t *testing.T) {
	smtpConfig := SMTPConfig{Addr: "127.0.0.1:1025", From: "no-reply@alder.example"}
	for name, want := range map[string]string{"capture": "capture", "smtp": "smtp", "none": "none"} {
		sender, err := NewSender(name, smtpConfig)
		if err != nil || sender.Name() != want {
			t.Errorf("NewSender(%q) = %v, %v", name, sender, err)
		}
	}
	if _, err := NewSender("sendgrid", smtpConfig); err == nil {
		t.Error("an unknown email driver was accepted")
	}
	if _, err := NewSender("smtp", SMTPConfig{}); err == nil {
		t.Error("the smtp driver was built without configuration")
	}
	for _, name := range []string{"capture", "none"} {
		sender, err := NewSMSSender(name)
		if err != nil || sender.Name() != name {
			t.Errorf("NewSMSSender(%q) = %v, %v", name, sender, err)
		}
	}
	if _, err := NewSMSSender("smtp"); err == nil {
		t.Error("an unknown SMS driver was accepted")
	}
}

func TestDriversThatDeliverNowhere(t *testing.T) {
	ctx := context.Background()
	valid := Message{To: "a@demo.alder.example", Subject: "Hello", Text: "Hello"}

	if id, err := (Capture{}).Send(ctx, valid); err != nil || id != "" {
		t.Errorf("Capture.Send = %q, %v; it must accept without inventing a provider id", id, err)
	}
	if _, err := (Capture{}).Send(ctx, Message{To: "nobody", Subject: "Hello", Text: "Hello"}); !errors.Is(err, ErrInvalidMessage) {
		t.Errorf("Capture accepted an invalid recipient: %v", err)
	}
	if _, err := (None{}).Send(ctx, valid); !errors.Is(err, ErrUnavailable) {
		t.Errorf("None.Send = %v, want ErrUnavailable", err)
	}
	if id, err := (SMSCapture{}).Send(ctx, SMS{To: "+923001234567", Body: "Code 123456", Template: "otp"}); err != nil || id != "" {
		t.Errorf("SMSCapture.Send = %q, %v", id, err)
	}
	if _, err := (SMSNone{}).Send(ctx, SMS{To: "+923001234567", Body: "x", Template: "t"}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("SMSNone.Send = %v, want ErrUnavailable", err)
	}
	if IsPermanent(ErrUnavailable) || !IsPermanent(invalidf("x")) {
		t.Error("IsPermanent: a missing provider can be fixed, an invalid message cannot")
	}
}
