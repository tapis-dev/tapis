package source

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
)

func TestFolderSourceEmitsMatchingFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "inv1.txt"), []byte("invoice one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignore.exe"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := NewFolder("supplier_invoices", dir, 20*time.Millisecond, []string{".txt", ".pdf"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var got []plugin.RawDocument
	go func() {
		_ = fs.Watch(ctx, func(doc plugin.RawDocument) error {
			mu.Lock()
			got = append(got, doc)
			mu.Unlock()
			cancel()
			return nil
		})
	}()

	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for folder source")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].Filename != "inv1.txt" {
		t.Fatalf("unexpected emitted docs: %+v", got)
	}
}

func TestIMAPSourcePollOnce(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	sampleAttachment := base64.StdEncoding.EncodeToString([]byte("PDF-SAMPLE-BYTES"))
	rawEmail := strings.Join([]string{
		"From: billing@supplier.test",
		"Subject: Invoice 001",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="BOUND"`,
		"",
		"--BOUND",
		`Content-Type: application/pdf; name="inv_001.pdf"`,
		`Content-Disposition: attachment; filename="inv_001.pdf"`,
		"Content-Transfer-Encoding: base64",
		"",
		sampleAttachment,
		"--BOUND--",
		"",
	}, "\r\n")

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = fmt.Fprint(conn, "* OK Mock IMAP ready\r\n")
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			parts := strings.Fields(sc.Text())
			if len(parts) < 2 {
				continue
			}
			tag, cmd := parts[0], strings.ToUpper(parts[1])
			switch cmd {
			case "LOGIN":
				_, _ = fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
			case "SELECT":
				_, _ = fmt.Fprintf(conn, "%s OK SELECT completed\r\n", tag)
			case "UID":
				sub := ""
				if len(parts) >= 3 {
					sub = strings.ToUpper(parts[2])
				}
				switch sub {
				case "SEARCH":
					_, _ = fmt.Fprintf(conn, "* SEARCH 101\r\n%s OK UID SEARCH completed\r\n", tag)
				case "FETCH":
					_, _ = fmt.Fprintf(conn, "* 1 FETCH (UID 101 BODY[] {%d}\r\n%s)\r\n%s OK UID FETCH completed\r\n", len(rawEmail), rawEmail, tag)
				case "STORE":
					_, _ = fmt.Fprintf(conn, "%s OK UID STORE completed\r\n", tag)
				}
			case "LOGOUT":
				_, _ = fmt.Fprintf(conn, "* BYE\r\n%s OK LOGOUT\r\n", tag)
				return
			}
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)

	im := NewIMAP("supplier_invoices", host, port, "user", "pass", "INBOX", false, time.Minute, []string{".pdf"})
	var got []plugin.RawDocument
	if err := im.PollOnce(context.Background(), func(doc plugin.RawDocument) error {
		got = append(got, doc)
		return nil
	}); err != nil {
		t.Fatalf("PollOnce: %v", err)
	}
	if len(got) != 1 || got[0].Filename != "inv_001.pdf" || string(got[0].Bytes) != "PDF-SAMPLE-BYTES" {
		t.Fatalf("unexpected IMAP attachments: %+v", got)
	}
}

func TestS3SourcePollOnce(t *testing.T) {
	var sawSig bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			sawSig = true
		}
		if r.URL.Path == "/invoices/" {
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult>
  <Contents><Key>2026/inv_77.pdf</Key><ETag>"abc"</ETag><Size>12</Size></Contents>
</ListBucketResult>`))
			return
		}
		if r.URL.Path == "/invoices/2026/inv_77.pdf" {
			_, _ = w.Write([]byte("S3-PDF-BYTES"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	s3 := NewS3("supplier_invoices", srv.URL, "invoices", "2026/", "ap-southeast-1", "AKIA_TEST", "SECRET_TEST", time.Minute, []string{".pdf"})
	var got []plugin.RawDocument
	if err := s3.PollOnce(context.Background(), func(doc plugin.RawDocument) error {
		got = append(got, doc)
		return nil
	}); err != nil {
		t.Fatalf("S3 PollOnce: %v", err)
	}
	if !sawSig || len(got) != 1 || got[0].Filename != "inv_77.pdf" || string(got[0].Bytes) != "S3-PDF-BYTES" {
		t.Fatalf("unexpected S3 result: sawSig=%v got=%+v", sawSig, got)
	}
}
