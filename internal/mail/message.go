package mail

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strings"
	"time"
)

// Message is one rendered mail to one recipient.
type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string
	// Date is the Date header; now when zero.
	Date time.Time
	// Attachments are added after the text and HTML parts.
	Attachments []Attachment
}

// Attachment is a file sent with a message.
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

func (m Message) check() error {
	to := m.To
	if code := CheckAddress(&to); code != "" || to != m.To {
		return &Error{Code: CodeRejected, Detail: "invalid recipient address"}
	}
	if strings.ContainsAny(m.Subject, "\r\n") {
		return &Error{Code: CodeFailed, Detail: "invalid subject"}
	}
	return nil
}

func header(b *bytes.Buffer, k, v string) {
	b.WriteString(k)
	b.WriteString(": ")
	b.WriteString(v)
	b.WriteString("\r\n")
}

// bytes renders the message as multipart/alternative with quoted-printable
// UTF-8 parts, wrapped in multipart/mixed with base64 parts when it has
// attachments.
func (m Message) bytes(c Config) ([]byte, error) {
	date := m.Date
	if date.IsZero() {
		date = time.Now()
	}
	domain := "localhost"
	if at := strings.LastIndexByte(c.FromAddress, '@'); at >= 0 {
		domain = c.FromAddress[at+1:]
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, part := range []struct{ typ, content string }{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		pw, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.typ + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(pw)
		if _, err := qp.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(part.content, "\r\n", "\n"), "\n", "\r\n"))); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	contentType := "multipart/alternative; boundary=" + mw.Boundary()
	out := body.Bytes()
	if len(m.Attachments) > 0 {
		var mixed bytes.Buffer
		xw := multipart.NewWriter(&mixed)
		alt, err := xw.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType}})
		if err != nil {
			return nil, err
		}
		if _, err := alt.Write(out); err != nil {
			return nil, err
		}
		for _, a := range m.Attachments {
			pw, err := xw.CreatePart(textproto.MIMEHeader{
				"Content-Type":              {mime.FormatMediaType(a.ContentType, map[string]string{"name": a.Name})},
				"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": a.Name})},
				"Content-Transfer-Encoding": {"base64"},
			})
			if err != nil {
				return nil, err
			}
			enc := base64.StdEncoding.EncodeToString(a.Data)
			for len(enc) > 76 {
				if _, err := io.WriteString(pw, enc[:76]+"\r\n"); err != nil {
					return nil, err
				}
				enc = enc[76:]
			}
			if _, err := io.WriteString(pw, enc+"\r\n"); err != nil {
				return nil, err
			}
		}
		if err := xw.Close(); err != nil {
			return nil, err
		}
		out = mixed.Bytes()
		contentType = "multipart/mixed; boundary=" + xw.Boundary()
	}

	var b bytes.Buffer
	from := "<" + c.FromAddress + ">"
	if c.FromName != "" {
		from = mime.QEncoding.Encode("utf-8", c.FromName) + " " + from
	}
	header(&b, "From", from)
	header(&b, "To", "<"+m.To+">")
	header(&b, "Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	header(&b, "Date", date.Format(time.RFC1123Z))
	header(&b, "Message-ID", fmt.Sprintf("<%s@%s>", hex.EncodeToString(id), domain))
	header(&b, "MIME-Version", "1.0")
	header(&b, "Auto-Submitted", "auto-generated")
	header(&b, "X-Auto-Response-Suppress", "All")
	header(&b, "Content-Type", contentType)
	b.WriteString("\r\n")
	b.Write(out)
	return b.Bytes(), nil
}
