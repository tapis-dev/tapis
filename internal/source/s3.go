package source

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tapis-dev/tapis/internal/netguard"
	"github.com/tapis-dev/tapis/internal/plugin"
)

const (
	maxS3ObjectBytes = 25 << 20 // 25 MiB
	maxS3XMLBytes    = 10 << 20 // 10 MiB
	maxS3ListPages   = 50
)

// S3Source polls an S3-compatible bucket (AWS S3, Cloudflare R2, MinIO) using pure-Go AWS SigV4.
type S3Source struct {
	PipelineName string
	Endpoint     string
	Bucket       string
	Prefix       string
	Region       string
	AccessKey    string
	SecretKey    string
	PollInterval time.Duration
	Accept       map[string]struct{}
	Client       *http.Client
	seen         map[string]string
}

func NewS3(pipelineName, endpoint, bucket, prefix, region, accessKey, secretKey string, pollInterval time.Duration, accept []string) *S3Source {
	if region == "" {
		region = "us-east-1"
	}
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://%s.s3.%s.amazonaws.com", bucket, region)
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
	return &S3Source{
		PipelineName: pipelineName,
		Endpoint:     strings.TrimRight(endpoint, "/"),
		Bucket:       bucket,
		Prefix:       prefix,
		Region:       region,
		AccessKey:    accessKey,
		SecretKey:    secretKey,
		PollInterval: pollInterval,
		Accept:       extSet,
		Client:       netguard.SafeHTTPClient(30 * time.Second),
		seen:         make(map[string]string),
	}
}

func (s *S3Source) Name() string { return "s3" }

func (s *S3Source) Watch(ctx context.Context, emit func(plugin.RawDocument) error) error {
	if err := s.PollOnce(ctx, emit); err != nil && ctx.Err() == nil {
		slog.Warn("s3_poll_failed", "pipeline", s.PipelineName, "bucket", s.Bucket, "error", err)
	}
	ticker := time.NewTicker(s.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := s.PollOnce(ctx, emit); err != nil && ctx.Err() == nil {
				slog.Warn("s3_poll_failed", "pipeline", s.PipelineName, "bucket", s.Bucket, "error", err)
			}
		}
	}
}

type listBucketResult struct {
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
	Contents              []struct {
		Key  string `xml:"Key"`
		ETag string `xml:"ETag"`
		Size int64  `xml:"Size"`
	} `xml:"Contents"`
}

func (s *S3Source) PollOnce(ctx context.Context, emit func(plugin.RawDocument) error) error {
	present := make(map[string]struct{})
	continuationToken := ""

	for page := 0; page < maxS3ListPages; page++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		params := map[string]string{"list-type": "2"}
		if s.Prefix != "" {
			params["prefix"] = s.Prefix
		}
		if continuationToken != "" {
			params["continuation-token"] = continuationToken
		}
		listURL := s.objectBaseURL() + "/?" + awsCanonicalQuery(params)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
		if err != nil {
			return err
		}
		s.signRequest(req)

		resp, err := s.Client.Do(req)
		if err != nil {
			return fmt.Errorf("s3 list %s: %w", s.Bucket, err)
		}
		if resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			return fmt.Errorf("s3 list returned HTTP %d", resp.StatusCode)
		}

		var parsed listBucketResult
		err = xml.NewDecoder(io.LimitReader(resp.Body, maxS3XMLBytes)).Decode(&parsed)
		_ = resp.Body.Close()
		if err != nil {
			return fmt.Errorf("decode s3 xml: %w", err)
		}

		for _, obj := range parsed.Contents {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			present[obj.Key] = struct{}{}
			if obj.Size == 0 || strings.HasSuffix(obj.Key, "/") {
				continue
			}
			if obj.Size > maxS3ObjectBytes {
				slog.Warn("s3_object_too_large", "pipeline", s.PipelineName, "key", obj.Key, "size", obj.Size)
				s.seen[obj.Key] = obj.ETag
				continue
			}
			filename := path.Base(obj.Key)
			ext := strings.ToLower(filepath.Ext(filename))
			if len(s.Accept) > 0 {
				if _, ok := s.Accept[ext]; !ok {
					continue
				}
			}
			if prevETag, ok := s.seen[obj.Key]; ok && prevETag == obj.ETag {
				continue
			}

			objURL := s.objectBaseURL() + "/" + escapeS3Key(obj.Key)
			getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, objURL, nil)
			if err != nil {
				continue
			}
			s.signRequest(getReq)
			getResp, err := s.Client.Do(getReq)
			if err != nil {
				slog.Warn("s3_get_failed", "pipeline", s.PipelineName, "key", obj.Key, "error", err)
				continue
			}
			raw, err := io.ReadAll(io.LimitReader(getResp.Body, maxS3ObjectBytes+1))
			_ = getResp.Body.Close()
			if err != nil || getResp.StatusCode >= 300 || len(raw) == 0 {
				continue
			}
			if len(raw) > maxS3ObjectBytes {
				slog.Warn("s3_object_exceeds_limit", "pipeline", s.PipelineName, "key", obj.Key)
				continue
			}

			if err := emit(plugin.RawDocument{
				Pipeline:    s.PipelineName,
				Filename:    filename,
				ContentType: detectMIME(filename, raw),
				Bytes:       raw,
				SourceMeta: map[string]string{
					"origin": "s3",
					"bucket": s.Bucket,
					"key":    obj.Key,
				},
			}); err == nil {
				s.seen[obj.Key] = obj.ETag
			} else {
				slog.Warn("s3_emit_failed", "pipeline", s.PipelineName, "key", obj.Key, "error", err)
			}
		}

		if !parsed.IsTruncated || strings.TrimSpace(parsed.NextContinuationToken) == "" {
			break
		}
		continuationToken = parsed.NextContinuationToken
	}

	// Evict deleted bucket keys so s.seen stays bounded.
	for k := range s.seen {
		if _, ok := present[k]; !ok {
			delete(s.seen, k)
		}
	}
	return nil
}

func (s *S3Source) objectBaseURL() string {
	// Path-style for custom endpoints (MinIO/R2/local tests); virtual-host for default AWS URL.
	if strings.Contains(s.Endpoint, "://"+s.Bucket+".") {
		return s.Endpoint
	}
	return s.Endpoint + "/" + s.Bucket
}

// awsURIEncode performs strict RFC 3986 percent-encoding required by AWS SigV4.
func awsURIEncode(in string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(in); i++ {
		c := in[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else if c == '/' && !encodeSlash {
			b.WriteByte('/')
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func awsCanonicalQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, awsURIEncode(k, true)+"="+awsURIEncode(params[k], true))
	}
	return strings.Join(parts, "&")
}

func escapeS3Key(key string) string {
	return awsURIEncode(strings.TrimPrefix(key, "/"), false)
}

func (s *S3Source) signRequest(req *http.Request) {
	if s.AccessKey == "" || s.SecretKey == "" {
		return
	}
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	emptyHash := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", emptyHash)

	canonicalURI := awsURIEncode(req.URL.Path, false)
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	// Preserve strict RFC 3986 query string ordering & %20 encoding.
	qParams := make(map[string]string)
	for k, vals := range req.URL.Query() {
		if len(vals) > 0 {
			qParams[k] = vals[0]
		}
	}
	canonicalQuery := awsCanonicalQuery(qParams)
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", req.URL.Host, emptyHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		req.Method, canonicalURI, canonicalQuery, canonicalHeaders, signedHeaders, emptyHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.Region)
	crHash := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256", amzDate, scope, hex.EncodeToString(crHash[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.SecretKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.Region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.AccessKey, scope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(data))
	return h.Sum(nil)
}
