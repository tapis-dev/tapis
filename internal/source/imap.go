package source

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/plugin"
)

const (
	maxIMAPMessageBytes = 25 << 20 // 25 MiB
	maxIMAPLineBytes    = 64 << 10 // 64 KiB
	maxMIMEDepth        = 8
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
	LocalOnly    bool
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
	if err := im.PollOnce(ctx, emit); err != nil && ctx.Err() == nil {
		slog.Warn("imap_poll_failed", "pipeline", im.PipelineName, "host", im.Host, "error", err)
	}
	ticker := time.NewTicker(im.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := im.PollOnce(ctx, emit); err != nil && ctx.Err() == nil {
				slog.Warn("imap_poll_failed", "pipeline", im.PipelineName, "host", im.Host, "error", err)
			}
		}
	}
}

// PollOnce connects to the IMAP server, peeks UNSEEN messages by UID (without marking \Seen),
// extracts attachments, emits them into Tapis, and only marks \Seen after emit succeeds.
func (im *IMAPSource) PollOnce(ctx context.Context, emit func(plugin.RawDocument) error) error {
	uQ, err := quoteIMAP(im.Username)
	if err != nil {
		return fmt.Errorf("imap username: %w", err)
	}
	pQ, err := quoteIMAP(im.Password)
	if err != nil {
		return fmt.Errorf("imap password: %w", err)
	}
	mQ, err := quoteIMAP(im.Mailbox)
	if err != nil {
		return fmt.Errorf("imap mailbox: %w", err)
	}

	addr := net.JoinHostPort(im.Host, strconv.Itoa(im.Port))
	dialFn := netguard.SafeDialContext(15*time.Second, im.LocalOnly)
	rawConn, err := dialFn(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("imap dial %s: %w", addr, err)
	}
	var conn net.Conn = rawConn
	if im.UseTLS {
		tlsConn := tls.Client(rawConn, &tls.Config{
			ServerName: im.Host,
			MinVersion: tls.VersionTLS12,
		})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return fmt.Errorf("imap tls handshake %s: %w", addr, err)
		}
		conn = tlsConn
	}
	defer conn.Close()
	// Abort blocking socket reads/writes promptly if context is canceled during shutdown.
	stopCancel := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	defer stopCancel()

	c := &imapConn{conn: conn, r: bufio.NewReaderSize(conn, 32<<10)}
	if _, err := c.readLine(); err != nil { // server greeting
		return fmt.Errorf("imap greeting: %w", err)
	}
	if _, err := c.cmd("LOGIN %s %s", uQ, pQ); err != nil {
		return fmt.Errorf("imap login: %w", err)
	}
	defer func() {
		if ctx.Err() == nil {
			_, _ = c.cmd("LOGOUT")
		}
	}()

	if _, err := c.cmd("SELECT %s", mQ); err != nil {
		return fmt.Errorf("imap select: %w", err)
	}
	searchLines, err := c.cmd("UID SEARCH UNSEEN")
	if err != nil {
		return fmt.Errorf("imap uid search: %w", err)
	}
	uids := parseSearchIDs(searchLines)
	for _, uid := range uids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !isNumericToken(uid) {
			continue
		}
		rawMsg, err := c.uidFetchBodyPeek(uid)
		if err != nil {
			slog.Warn("imap_fetch_failed", "pipeline", im.PipelineName, "uid", uid, "error", err)
			continue
		}
		if len(rawMsg) == 0 {
			continue
		}
		docs := extractAttachments(im.PipelineName, rawMsg, im.Accept)
		allOK := true
		for _, d := range docs {
			if err := emit(d); err != nil {
				allOK = false
				slog.Warn("imap_emit_failed", "pipeline", im.PipelineName, "uid", uid, "file", d.Filename, "error", err)
			}
		}
		if allOK {
			if _, err := c.cmd(`UID STORE %s +FLAGS.SILENT (\Seen)`, uid); err != nil {
				slog.Warn("imap_mark_seen_failed", "pipeline", im.PipelineName, "uid", uid, "error", err)
			}
		}
	}
	return nil
}

type imapConn struct {
	conn net.Conn
	r    *bufio.Reader
	seq  int
}

func (c *imapConn) bumpDeadline(d time.Duration) {
	_ = c.conn.SetDeadline(time.Now().Add(d))
}

func (c *imapConn) readLine() (string, error) {
	c.bumpDeadline(20 * time.Second)
	var buf []byte
	for {
		frag, isPrefix, err := c.r.ReadLine()
		if len(buf)+len(frag) > maxIMAPLineBytes {
			return "", fmt.Errorf("imap response line exceeds %d bytes", maxIMAPLineBytes)
		}
		buf = append(buf, frag...)
		if err != nil {
			return string(buf), err
		}
		if !isPrefix {
			return string(buf), nil
		}
	}
}

func (c *imapConn) cmd(format string, args ...any) ([]string, error) {
	c.bumpDeadline(20 * time.Second)
	c.seq++
	tag := fmt.Sprintf("A%04d", c.seq)
	line := fmt.Sprintf("%s "+format+"\r\n", append([]any{tag}, args...)...)
	if _, err := io.WriteString(c.conn, line); err != nil {
		return nil, err
	}
	const maxIMAPCmdLines = 2000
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
		if len(lines) >= maxIMAPCmdLines {
			return lines, fmt.Errorf("imap command exceeded %d response lines", maxIMAPCmdLines)
		}
		lines = append(lines, resp)
	}
}

func (c *imapConn) uidFetchBodyPeek(uid string) ([]byte, error) {
	c.bumpDeadline(30 * time.Second)
	c.seq++
	tag := fmt.Sprintf("A%04d", c.seq)
	if _, err := fmt.Fprintf(c.conn, "%s UID FETCH %s (BODY.PEEK[])\r\n", tag, uid); err != nil {
		return nil, err
	}
	const maxIMAPFetchLines = 2000
	var payload []byte
	lineCount := 0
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
		lineCount++
		if lineCount > maxIMAPFetchLines {
			return nil, fmt.Errorf("imap fetch uid %s exceeded %d response lines", uid, maxIMAPFetchLines)
		}
		// Detect IMAP literal size `{N}` at end of line. Immediately close connection on oversized literals
		// instead of hanging up to 45s draining untrusted gigabytes.
		if open := strings.LastIndex(line, "{"); open >= 0 && strings.HasSuffix(line, "}") {
			sizeStr := line[open+1 : len(line)-1]
			if n, err := strconv.Atoi(sizeStr); err == nil && n > 0 {
				if n > maxIMAPMessageBytes {
					_ = c.conn.Close()
					return nil, fmt.Errorf("imap message uid %s exceeds %d MiB limit", uid, maxIMAPMessageBytes>>20)
				}
				c.bumpDeadline(45 * time.Second)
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

func isNumericToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func quoteIMAP(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n\x00") {
		return "", errors.New("contains forbidden control characters")
	}
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`, nil
}

func extractAttachments(pipelineName string, rawEmail []byte, accept map[string]struct{}) []plugin.RawDocument {
	msg, err := mail.ReadMessage(bytes.NewReader(rawEmail))
	if err != nil {
		return nil
	}
	meta := map[string]string{
		"origin":  "email_imap",
		"from":    msg.Header.Get("From"),
		"subject": msg.Header.Get("Subject"),
	}
	var docs []plugin.RawDocument
	walkMIMEPart(pipelineName, msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), "", msg.Body, accept, meta, 0, &docs)
	return docs
}

func walkMIMEPart(pipelineName, contentType, transferEncoding, fallbackFilename string, body io.Reader, accept map[string]struct{}, meta map[string]string, depth int, out *[]plugin.RawDocument) {
	if depth > maxMIMEDepth {
		return
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return
	}
	lowerType := strings.ToLower(mediaType)
	if strings.HasPrefix(lowerType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return
		}
		mr := multipart.NewReader(body, boundary)
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			partCT := part.Header.Get("Content-Type")
			partCTE := part.Header.Get("Content-Transfer-Encoding")
			partName := part.FileName()
			if partName == "" {
				if _, pParams, pErr := mime.ParseMediaType(partCT); pErr == nil {
					partName = pParams["name"]
				}
			}
			partMedia, _, _ := mime.ParseMediaType(partCT)
			if strings.HasPrefix(strings.ToLower(partMedia), "multipart/") {
				walkMIMEPart(pipelineName, partCT, partCTE, "", part, accept, meta, depth+1, out)
			} else if partName != "" {
				collectAttachmentPart(pipelineName, partName, partCTE, part, accept, meta, out)
			}
			_ = part.Close()
		}
		return
	}
	name := fallbackFilename
	if name == "" {
		name = params["name"]
	}
	if name != "" {
		collectAttachmentPart(pipelineName, name, transferEncoding, body, accept, meta, out)
	}
}

func collectAttachmentPart(pipelineName, filename, transferEncoding string, r io.Reader, accept map[string]struct{}, meta map[string]string, out *[]plugin.RawDocument) {
	ext := strings.ToLower(filepath.Ext(filename))
	if len(accept) > 0 {
		if _, ok := accept[ext]; !ok {
			return
		}
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxIMAPMessageBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxIMAPMessageBytes {
		return
	}
	cte := strings.ToLower(strings.TrimSpace(transferEncoding))
	switch cte {
	case "base64":
		cleaned := strings.NewReplacer("\r", "", "\n", "", " ", "", "\t", "").Replace(string(raw))
		decoded, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			slog.Warn("imap_base64_decode_failed", "pipeline", pipelineName, "file", filename, "error", err)
			return
		}
		raw = decoded
	case "quoted-printable":
		decoded, err := io.ReadAll(io.LimitReader(quotedprintable.NewReader(bytes.NewReader(raw)), maxIMAPMessageBytes+1))
		if err != nil || len(decoded) > maxIMAPMessageBytes {
			return
		}
		raw = decoded
	}
	if len(raw) == 0 {
		return
	}
	metaCopy := make(map[string]string, len(meta))
	for k, v := range meta {
		metaCopy[k] = v
	}
	*out = append(*out, plugin.RawDocument{
		Pipeline:    pipelineName,
		Filename:    filename,
		ContentType: detectMIME(filename, raw),
		Bytes:       raw,
		SourceMeta:  metaCopy,
	})
}
