package s3api

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/object"
	"github.com/VibolSovichea/distributed-drive/internal/sigv4"
)

const testAccount = "01J00000000000000000000000"

type stubBuckets struct {
	create func(accountID, name string) (metadata.Pool, error)
	get    func(accountID, name string) (metadata.Pool, error)
	list   func(accountID string) ([]metadata.Pool, error)
	delete func(accountID, name string) error
}

func (s *stubBuckets) Create(_ context.Context, accountID, name string) (metadata.Pool, error) {
	return s.create(accountID, name)
}

func (s *stubBuckets) Get(_ context.Context, accountID, name string) (metadata.Pool, error) {
	return s.get(accountID, name)
}

func (s *stubBuckets) List(_ context.Context, accountID string) ([]metadata.Pool, error) {
	return s.list(accountID)
}

func (s *stubBuckets) Delete(_ context.Context, accountID, name string) error {
	return s.delete(accountID, name)
}

type stubAuth struct {
	principal Principal
	err       error
}

func (a stubAuth) Authenticate(_ context.Context, _ *http.Request) (Principal, error) {
	return a.principal, a.err
}

func newTestServer(t *testing.T, buckets object.Service, auth Authenticator) *Server {
	t.Helper()

	srv, err := New(Config{
		Buckets: buckets,
		Auth:    auth,
		Region:  "us-east-1",
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:     func() time.Time { return time.Unix(0, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	return srv
}

func do(t *testing.T, srv *Server, method, target string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func defaultBuckets() *stubBuckets {
	return &stubBuckets{
		create: func(_, name string) (metadata.Pool, error) {
			return metadata.Pool{BucketName: name, Name: name}, nil
		},
		get: func(_, name string) (metadata.Pool, error) {
			return metadata.Pool{BucketName: name}, nil
		},
		list: func(string) ([]metadata.Pool, error) {
			now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
			return []metadata.Pool{
				{BucketName: "alpha", CreatedAt: now},
				{BucketName: "beta", CreatedAt: now},
			}, nil
		},
		delete: func(string, string) error { return nil },
	}
}

func TestListBuckets(t *testing.T) {
	t.Parallel()

	var gotAccount string
	buckets := defaultBuckets()
	buckets.list = func(accountID string) ([]metadata.Pool, error) {
		gotAccount = accountID
		return defaultBuckets().list(accountID)
	}

	srv := newTestServer(t, buckets, stubAuth{principal: Principal{AccountID: testAccount}})
	rec := do(t, srv, http.MethodGet, "/")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body)
	}
	if gotAccount != testAccount {
		t.Errorf("account = %q, want %q", gotAccount, testAccount)
	}
	if got := rec.Header().Get(amzRequestIDHeader); got == "" {
		t.Error("X-Amz-Request-Id is empty")
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Errorf("Content-Type = %q, want application/xml", ct)
	}

	var result listAllMyBucketsResultXML
	if err := xml.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decoding response: %v\n%s", err, rec.Body)
	}
	if result.Xmlns != s3Namespace {
		t.Errorf("namespace = %q, want %q", result.Xmlns, s3Namespace)
	}
	if result.Owner.ID != testAccount {
		t.Errorf("owner = %q, want %q", result.Owner.ID, testAccount)
	}
	if len(result.Buckets.Bucket) != 2 ||
		result.Buckets.Bucket[0].Name != "alpha" ||
		result.Buckets.Bucket[1].Name != "beta" {
		t.Errorf("buckets = %+v, want alpha and beta", result.Buckets.Bucket)
	}
}

func TestCreateBucket(t *testing.T) {
	t.Parallel()

	var gotAccount, gotName string
	buckets := defaultBuckets()
	buckets.create = func(accountID, name string) (metadata.Pool, error) {
		gotAccount, gotName = accountID, name
		return metadata.Pool{BucketName: name}, nil
	}

	srv := newTestServer(t, buckets, stubAuth{principal: Principal{AccountID: testAccount}})
	rec := do(t, srv, http.MethodPut, "/photos")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body)
	}
	if gotAccount != testAccount || gotName != "photos" {
		t.Errorf("Create(%q, %q), want (%q, %q)", gotAccount, gotName, testAccount, "photos")
	}
	if loc := rec.Header().Get("Location"); loc != "/photos" {
		t.Errorf("Location = %q, want /photos", loc)
	}

	var location locationXML
	if err := xml.Unmarshal(rec.Body.Bytes(), &location); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if location.Value != "/photos" {
		t.Errorf("body location = %q, want /photos", location.Value)
	}
}

func TestCreateBucketRejectsAnInvalidName(t *testing.T) {
	t.Parallel()

	buckets := defaultBuckets()
	buckets.create = func(_, name string) (metadata.Pool, error) {
		return metadata.Pool{}, fmt.Errorf("%w: %q", object.ErrInvalidBucketName, name)
	}

	srv := newTestServer(t, buckets, stubAuth{principal: Principal{AccountID: testAccount}})
	rec := do(t, srv, http.MethodPut, "/Bad_Name")

	assertS3Error(t, rec, http.StatusBadRequest, "InvalidBucketName")
}

func TestHeadBucket(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, defaultBuckets(), stubAuth{principal: Principal{AccountID: testAccount}})
	rec := do(t, srv, http.MethodHead, "/photos")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("x-amz-bucket-region"); got != "us-east-1" {
		t.Errorf("x-amz-bucket-region = %q, want us-east-1", got)
	}
}

func TestHeadBucketMissingHasNoBody(t *testing.T) {
	t.Parallel()

	buckets := defaultBuckets()
	buckets.get = func(_, name string) (metadata.Pool, error) {
		return metadata.Pool{}, fmt.Errorf("%w: %s", object.ErrNoSuchBucket, name)
	}

	srv := newTestServer(t, buckets, stubAuth{principal: Principal{AccountID: testAccount}})
	rec := do(t, srv, http.MethodHead, "/missing")

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want no body for HEAD", rec.Body)
	}
	if got := rec.Header().Get(amzRequestIDHeader); got == "" {
		t.Error("X-Amz-Request-Id is empty")
	}
}

func TestDeleteBucket(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, defaultBuckets(), stubAuth{principal: Principal{AccountID: testAccount}})
	rec := do(t, srv, http.MethodDelete, "/photos")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusNoContent, rec.Body)
	}
}

func TestDeleteBucketNotEmpty(t *testing.T) {
	t.Parallel()

	buckets := defaultBuckets()
	buckets.delete = func(_, name string) error {
		return fmt.Errorf("%w: %s", object.ErrBucketNotEmpty, name)
	}

	srv := newTestServer(t, buckets, stubAuth{principal: Principal{AccountID: testAccount}})
	rec := do(t, srv, http.MethodDelete, "/photos")

	assertS3Error(t, rec, http.StatusConflict, "BucketNotEmpty")
}

func TestObjectRoutesAreNotImplementedYet(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, defaultBuckets(), stubAuth{principal: Principal{AccountID: testAccount}})

	for _, test := range []struct {
		method string
		target string
	}{
		{http.MethodGet, "/photos/cat.jpg"},
		{http.MethodGet, "/photos"},
		{http.MethodPost, "/photos"},
	} {
		rec := do(t, srv, test.method, test.target)
		assertS3Error(t, rec, http.StatusNotImplemented, "NotImplemented")
	}
}

func TestAuthenticationFailureBecomesAnS3Error(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, defaultBuckets(), stubAuth{err: sigv4.ErrSignatureMismatch})
	rec := do(t, srv, http.MethodGet, "/")

	assertS3Error(t, rec, http.StatusForbidden, "SignatureDoesNotMatch")
	if got := rec.Header().Get(amzRequestIDHeader); got == "" {
		t.Error("X-Amz-Request-Id is empty")
	}
}

func TestMissingAuthenticationIsAccessDenied(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, defaultBuckets(), stubAuth{err: sigv4.ErrMissingAuthorization})
	rec := do(t, srv, http.MethodGet, "/")

	assertS3Error(t, rec, http.StatusForbidden, "AccessDenied")
}

func TestMethodNotAllowedIsXML(t *testing.T) {
	t.Parallel()

	srv := newTestServer(t, defaultBuckets(), stubAuth{principal: Principal{AccountID: testAccount}})
	rec := do(t, srv, http.MethodPatch, "/photos")

	assertS3Error(t, rec, http.StatusMethodNotAllowed, "MethodNotAllowed")
}

func assertS3Error(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()

	if rec.Code != status {
		t.Fatalf("status = %d, want %d: %s", rec.Code, status, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/xml") {
		t.Errorf("Content-Type = %q, want application/xml", ct)
	}

	var body errorEnvelope
	if err := xml.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding error body: %v\n%s", err, rec.Body)
	}
	if body.Code != code {
		t.Errorf("code = %q, want %q", body.Code, code)
	}
	if body.RequestID == "" {
		t.Error("RequestId is empty")
	}
	if body.Message == "" {
		t.Error("Message is empty")
	}
}
