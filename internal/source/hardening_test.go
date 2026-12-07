package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tapis-dev/tapis/internal/plugin"
)

func TestFolderSourceSkipsSymlinksAndTempFiles(t *testing.T) {
	outside := t.TempDir()
	secretFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("TOP_SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}

	watchDir := t.TempDir()
	if err := os.Symlink(secretFile, filepath.Join(watchDir, "leak.txt")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if err := os.WriteFile(filepath.Join(watchDir, "uploading.pdf.part"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(watchDir, "legit.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := NewFolder("supplier_invoices", watchDir, 10*time.Millisecond, []string{".txt", ".pdf"})
	var got []plugin.RawDocument
	emit := func(d plugin.RawDocument) error {
		got = append(got, d)
		return nil
	}
	// Two scans satisfy stability check for legit.txt; symlink and .part must never be emitted.
	_ = fs.scanOnce(context.Background(), emit)
	_ = fs.scanOnce(context.Background(), emit)

	if len(got) != 1 || got[0].Filename != "legit.txt" {
		t.Fatalf("expected only legit.txt (no symlink/temp file), got %+v", got)
	}
}

func TestS3SourcePaginationAndRFC3986Encoding(t *testing.T) {
	if enc := awsURIEncode("2026/Invoice (1) + copy.pdf", false); enc != "2026/Invoice%20%281%29%20%2B%20copy.pdf" {
		t.Fatalf("unexpected RFC3986 encoding: %q", enc)
	}
	pageCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bucket/" {
			pageCalls++
			w.Header().Set("Content-Type", "application/xml")
			if r.URL.Query().Get("continuation-token") == "" {
				_, _ = w.Write([]byte(`<ListBucketResult>
					<IsTruncated>true</IsTruncated>
					<NextContinuationToken>tok-2</NextContinuationToken>
					<Contents><Key>a.pdf</Key><ETag>"1"</ETag><Size>4</Size></Contents>
				</ListBucketResult>`))
				return
			}
			_, _ = w.Write([]byte(`<ListBucketResult>
				<IsTruncated>false</IsTruncated>
				<Contents><Key>b.pdf</Key><ETag>"2"</ETag><Size>4</Size></Contents>
			</ListBucketResult>`))
			return
		}
		_, _ = w.Write([]byte("PDF!"))
	}))
	defer srv.Close()

	s3 := NewS3("inv", srv.URL, "bucket", "", "us-east-1", "AK", "SK", time.Minute, []string{".pdf"})
	var got []string
	if err := s3.PollOnce(context.Background(), func(d plugin.RawDocument) error {
		got = append(got, d.Filename)
		return nil
	}); err != nil {
		t.Fatalf("PollOnce: %v", err)
	}
	if pageCalls != 2 || len(got) != 2 || got[0] != "a.pdf" || got[1] != "b.pdf" {
		t.Fatalf("expected 2 paginated objects [a.pdf b.pdf], got pages=%d docs=%v", pageCalls, got)
	}
}

func TestIMAPQuoteRejectsControlChars(t *testing.T) {
	if _, err := quoteIMAP("user\r\nLOGOUT"); err == nil {
		t.Fatal("expected quoteIMAP to reject CR/LF injection")
	}
	q, err := quoteIMAP(`alice"test`)
	if err != nil || !strings.Contains(q, `\"`) {
		t.Fatalf("unexpected quoteIMAP result: %q err=%v", q, err)
	}
}
