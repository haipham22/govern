package mailer

import (
	"bytes"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
)

// HTMLMessage renders a UTF-8 HTML email. Display names and subject are RFC 2047
// encoded when needed, which also neutralizes CR/LF header injection. The body
// is quoted-printable: rendered HTML often exceeds SMTP's 998-octet line limit.
func HTMLMessage(from, to *mail.Address, subject, html string) []byte {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", from.String())
	fmt.Fprintf(&buf, "To: %s\r\n", to.String())
	fmt.Fprintf(&buf, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", subject))
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString("Content-Type: text/html; charset=\"utf-8\"\r\n")
	buf.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	w := quotedprintable.NewWriter(&buf)
	_, _ = w.Write([]byte(html)) // bytes.Buffer never fails
	_ = w.Close()
	return buf.Bytes()
}
