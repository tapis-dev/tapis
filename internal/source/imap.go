package source

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
)

// IMAPSource polls an IMAP4rev1 mailbox for unseen emails and emits supported attachments.
type IMAPSource struct {
	PipelineName string
	Host         string
	Port         int
	Username     string
	Password     string
	Mailbox      string
	UseTLS       bool
	PollInterval time.Duration
	Accept       map[string]struct{}
}

func NewIMAP(pipelineName, host string, port int, username, password, mailbox string, useTLS bool, pollInterval time.Duration, accept []string) *IMAPSource {
	if port <= 0 {
		port = 993
	}
	if strings.TrimSpace(mailbox) == "" {
		mailbox = "INBOX"
	}
	if pollInterval <= 0 {
		pollInterval = 30 * time.Second
	}
	extSet := make(map[string]struct{}, len(accept))
	for _, ext := range accept {
		e := strings.ToLower(strings.TrimSpace(ext))
		if e != "" && !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		if e != "" {
			extSet[e] = struct{}{}
		}
	}
	return &IMAPSource{
		PipelineName: pipelineName,
		Host:         host,
		Port:         port,
		Username:     username,
		Password:     password,
		Mailbox:      mailbox,
		UseTLS:       useTLS,
		PollInterval: pollInterval,
		Accept:       extSet,
	}
}

func (im *IMAPSource) Name() string { return "email_imap" }

func (im *IMAPSource) Watch(ctx context.Context, emit func(plugin.RawDocument) error) error {
	_ = im.PollOnce(ctx, emit)
	ticker := time.NewTicker(im.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			_ = im.PollOnce(ctx, emit)
		}
	}
}

// PollOnce connects to the IMAP server, fetches UNSEEN messages, extracts matching
// attachments, and emits them into Tapis.
func (im *IMAPSource) PollOnce(ctx context.Context, emit func(plugin.RawDocument) error) error {
	addr := net.JoinHostPort(im.Host, strconv.Itoa(im.Port))
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if im.UseTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
			ServerName: im.Host,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("imap dial %s: %w", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(45 * time.Second))

	c := &imapConn{conn: conn, r: bufio.NewReader(conn)}
	if _, err := c.readLine(); err != nil { // server greeting
		return fmt.Errorf("imap greeting: %w", err)
	}
	if _, err := c.cmd("LOGIN %s %s", quoteIMAP(im.Username), quoteIMAP(im.Password)); err != nil {
		return fmt.Errorf("imap login: %w", err)
	}
	defer func() { _, _ = c.cmd("LOGOUT") }()

	if _, err := c.cmd("SELECT %s", quoteIMAP(im.Mailbox)); err != nil {
		return fmt.Errorf("imap select: %w", err)
	}
	searchLines, err := c.cmd("SEARCH UNSEEN")
	if err != nil {
		return fmt.Errorf("imap search: %w", err)
	}
	ids := parseSearchIDs(searchLines)
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rawMsg, err := c.fetchRFC822(id)
		if err != nil || len(rawMsg) == 0 {
			continue
		}
		docs := extractAttachments(im.PipelineName, rawMsg, im.Accept)
		for _, d := range docs {
			_ = emit(d)
		}
	}
	return nil
}

type imapConn struct {
	conn net.Conn
	r    *bufio.Reader
	seq  int
}

func (c *imapConn) readLine() (string, error) {
	line, err := c.r.ReadString('\n')
	return strings.TrimRight(line, "\r\n"), err
}

func (c *imapConn) cmd(format string, args ...any) ([]string, error) {
	c.seq++
	tag := fmt.Sprintf("A%04d", c.seq)
	line := fmt.Sprintf("%s "+format+"\r\n", append([]any{tag}, args...)...)
	if _, err := io.WriteString(c.conn, line); err != nil {
		return nil, err
	}
	var lines []string
	for {
		resp, err := c.readLine()
		if err != nil {
			return lines, err
		}
		if strings.HasPrefix(resp, tag+" ") {
			if !strings.HasPrefix(resp, tag+" OK") {
				return lines, fmt.Errorf("imap command failed: %s", resp)
			}
			return lines, nil
		}
		lines = append(lines, resp)
	}
}

func (c *imapConn) fetchRFC822(seqNum string) ([]byte, error) {
	c.seq++
	tag := fmt.Sprintf("A%04d", c.seq)
	if _, err := fmt.Fprintf(c.conn, "%s FETCH %s (RFC822)\r\n", tag, seqNum); err != nil {
		return nil, err
	}
	var payload []byte
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(line, tag+" ") {
			if !strings.HasPrefix(line, tag+" OK") {
				return nil, fmt.Errorf("imap fetch failed: %s", line)
			}
			return payload, nil
		}
		// Detect IMAP literal size `{N}` at end of line.
		if open := strings.LastIndex(line, "{"); open >= 0 && strings.HasSuffix(line, "}") {
			sizeStr := line[open+1 : len(line)-1]
			if n, err := strconv.Atoi(sizeStr); err == nil && n > 0 && n <= 25<<20 {
				buf := make([]byte, n)
				if _, err := io.ReadFull(c.r, buf); err != nil {
					return nil, err
				}
				payload = buf
			}
		}
	}
}

func parseSearchIDs(lines []string) []string {
	var ids []string
	for _, l := range lines {
		if strings.HasPrefix(l, "* SEARCH") {
			fields := strings.Fields(strings.TrimPrefix(l, "* SEARCH"))
			ids = append(ids, fields...)
		}
	}
	return ids
}

func quoteIMAP(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func extractAttachments(pipelineName string, rawEmail []byte, accept map[string]struct{}) []plugin.RawDocument {
	msg, err := mail.ReadMessage(bytes.NewReader(rawEmail))
	if err != nil {
		return nil
	}
	ct := msg.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil || !strings.HasPrefix(strings.ToLower(mediaType), "multipart/") {
		return nil
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	var docs []plugin.RawDocument
	for {
		part, err := mr.NextPart()
		if err != nil {
			break
		}
		filename := part.FileName()
		if filename == "" {
			_ = part.Close()
			continue
		}
		ext := strings.ToLower(filepath.Ext(filename))
		if len(accept) > 0 {
			if _, ok := accept[ext]; !ok {
				_ = part.Close()
				continue
			}
		}
		body, err := io.ReadAll(io.LimitReader(part, 25<<20))
		_ = part.Close()
		if err != nil || len(body) == 0 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(part.Header.Get("Content-Transfer-Encoding")), "base64") {
			if decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.ReplaceAll(string(body), "\r", ""), "\n", "")); err == nil {
				body = decoded
			}
		}
		docs = append(docs, plugin.RawDocument{
			Pipeline:    pipelineName,
			Filename:    filename,
			ContentType: detectMIME(filename, body),
			Bytes:       body,
			SourceMeta: map[string]string{
				"origin":  "email_imap",
				"from":    msg.Header.Get("From"),
				"subject": msg.Header.Get("Subject"),
			},
		})
	}
	return docs
}
