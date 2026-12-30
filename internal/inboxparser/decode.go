package inboxparser

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

const (
	// MaxMailBytes is the largest mail read. A larger one is refused whole.
	MaxMailBytes = 25 << 20
	maxNesting   = 8 // shared by nested parts and forwarded mails
)

// message is one mail with its parts decoded to UTF-8.
type message struct {
	from, subject string
	date          time.Time // zero when the mail has no readable Date
	html, plain   []string
	forwarded     []forwarded
}

// forwarded is an attached mail, not decoded yet.
type forwarded struct {
	raw   []byte
	depth int
}

func decodeMessage(raw []byte, depth int) (message, error) {
	if len(raw) > MaxMailBytes {
		return message{}, errors.New("mail is larger than 25 MB")
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return message{}, err
	}
	m := message{from: decodeHeader(msg.Header.Get("From")), subject: decodeHeader(msg.Header.Get("Subject"))}
	m.date, _ = msg.Header.Date()
	m.addPart(msg.Header.Get, msg.Body, depth)
	return m, nil
}

func decodeHeader(s string) string {
	dec := mime.WordDecoder{CharsetReader: charset.NewReaderLabel}
	if d, err := dec.DecodeHeader(s); err == nil {
		return d
	}
	return s
}

// addPart decodes one part and, for a container, the parts inside it. A part
// that cannot be decoded is left out; the others still count.
func (m *message) addPart(header func(string) string, body io.Reader, depth int) {
	if depth > maxNesting {
		return
	}
	kind, params, _ := mime.ParseMediaType(header("Content-Type"))
	if kind == "" {
		kind = "text/plain"
	}
	switch strings.ToLower(strings.TrimSpace(header("Content-Transfer-Encoding"))) {
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	}
	if kind == "message/rfc822" {
		if data, err := io.ReadAll(body); err == nil {
			m.forwarded = append(m.forwarded, forwarded{data, depth + 1})
		}
		return
	}
	if d, _, _ := mime.ParseMediaType(header("Content-Disposition")); d == "attachment" {
		return
	}
	if strings.HasPrefix(kind, "multipart/") {
		parts := multipart.NewReader(body, params["boundary"])
		for {
			part, err := parts.NextPart()
			if err != nil {
				return
			}
			m.addPart(part.Header.Get, part, depth+1)
		}
	}
	if kind != "text/html" && kind != "text/plain" {
		return
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return
	}
	text, ok := toUTF8(data, params["charset"], kind)
	if !ok {
		return
	}
	if kind == "text/html" {
		m.html = append(m.html, text)
	} else {
		m.plain = append(m.plain, text)
	}
}

// toUTF8 trusts the stated charset. Without one, UTF-8 is used when the bytes
// are valid UTF-8, then the charset an HTML page names itself, then Western
// European.
func toUTF8(data []byte, label, kind string) (string, bool) {
	if label == "" {
		if utf8.Valid(data) {
			return string(data), true
		}
		label = "windows-1252"
		if kind == "text/html" {
			_, label, _ = charset.DetermineEncoding(data, kind)
		}
	}
	r, err := charset.NewReaderLabel(label, bytes.NewReader(data))
	if err != nil {
		return "", false
	}
	out, err := io.ReadAll(r)
	return string(out), err == nil
}
