package mailer

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mode int

const (
	plain mode = iota
	startTLS
	implicitTLS
)

type session struct {
	auth, body string
	tls        bool
}

// fakeServer accepts one SMTP session and reports what it received.
func fakeServer(t *testing.T, md mode, authReply string) (*Mailer, <-chan session) {
	t.Helper()
	certSrv := httptest.NewTLSServer(nil) // borrows a cert valid for 127.0.0.1
	t.Cleanup(certSrv.Close)
	serverTLS := &tls.Config{Certificates: certSrv.TLS.Certificates}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	out := make(chan session, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		var s session
		defer func() { out <- s }()
		if md == implicitTLS {
			conn, s.tls = tls.Server(conn, serverTLS), true
		}
		r := bufio.NewReader(conn)
		reply := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
		reply("220 fake")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch cmd := strings.ToUpper(strings.Fields(line)[0]); cmd {
			case "EHLO":
				if md == startTLS && !s.tls {
					reply("250-fake")
					reply("250 STARTTLS")
				} else {
					reply("250-fake")
					reply("250 AUTH PLAIN")
				}
			case "STARTTLS":
				reply("220 go")
				conn, s.tls = tls.Server(conn, serverTLS), true
				r = bufio.NewReader(conn)
			case "AUTH":
				raw, _ := base64.StdEncoding.DecodeString(strings.Fields(line)[2])
				s.auth = string(raw)
				reply(authReply)
			case "DATA":
				reply("354 go")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					s.body += l
				}
				reply("250 ok")
			case "QUIT":
				reply("221 bye")
				return
			default:
				reply("250 ok")
			}
		}
	}()

	host, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	m := New(Config{Host: host, Port: port, Username: "user", Password: "secret", ImplicitTLS: md == implicitTLS})
	m.tlsConfig.RootCAs = certSrv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return m, out
}

func TestSend(t *testing.T) {
	for name, md := range map[string]mode{"plain localhost": plain, "starttls": startTLS, "implicit tls": implicitTLS} {
		t.Run(name, func(t *testing.T) {
			m, out := fakeServer(t, md, "235 ok")
			require.NoError(t, m.Send(context.Background(), "a@x.y", "b@x.y", []byte("Subject: hi\r\n\r\nbody")))
			s := <-out
			assert.Equal(t, "\x00user\x00secret", s.auth)
			assert.Equal(t, md != plain, s.tls)
			assert.Contains(t, s.body, "body")
		})
	}
}

func TestSendWithoutCredentialsSkipsAuth(t *testing.T) {
	m, out := fakeServer(t, plain, "235 ok")
	m.cfg.Username = ""
	require.NoError(t, m.Send(context.Background(), "a@x.y", "b@x.y", []byte("\r\nbody")))
	assert.Empty(t, (<-out).auth)
}

func TestSendRejectedAuthDoesNotLeakPassword(t *testing.T) {
	m, out := fakeServer(t, plain, "535 bad credentials")
	err := m.Send(context.Background(), "a@x.y", "b@x.y", []byte("\r\nbody"))
	require.ErrorContains(t, err, "smtp auth")
	assert.NotContains(t, err.Error(), "secret")
	assert.Empty(t, (<-out).body)
}

func TestSendHonorsContext(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") // accepts, never greets
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	require.Error(t, New(Config{Host: host, Port: port}).Send(ctx, "a@x.y", "b@x.y", nil))
	assert.Less(t, time.Since(start), 3*time.Second)
}

func TestHTMLMessage(t *testing.T) {
	html := "<p>Chào bạn " + strings.Repeat("x", 3000) + "</p>"
	raw := HTMLMessage(&mail.Address{Name: "Tài khoản", Address: "a@x.y"}, &mail.Address{Address: "b@x.y"},
		"Đặt lại\r\nBcc: evil@x.y", html)
	for _, line := range strings.Split(string(raw), "\r\n") {
		assert.LessOrEqual(t, len(line), 998)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	require.NoError(t, err)
	assert.Empty(t, msg.Header.Get("Bcc"))
	from, err := msg.Header.AddressList("From")
	require.NoError(t, err)
	assert.Equal(t, "Tài khoản", from[0].Name)
	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	require.NoError(t, err)
	assert.Equal(t, html, string(body))
}
