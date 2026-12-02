package sigv4

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

var vectorTime = time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)

func lookupVectorSecret(accessKey string) (string, bool) {
	if accessKey == vectorKeyID {
		return vectorSecret, true
	}
	return "", false
}

func headerValue(headers map[string][]string, name string) string {
	for key, values := range headers {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

func signInput(t *testing.T, in Input, signed []string, scope Scope) Input {
	t.Helper()

	payload := in.PayloadHash
	if payload == "" {
		payload = headerValue(in.Headers, "x-amz-content-sha256")
	}

	timestamp := headerValue(in.Headers, "x-amz-date")
	if timestamp == "" {
		timestamp = headerValue(in.Headers, "date")
	}

	canonical, err := BuildCanonicalRequest(
		in.Method, in.Path, in.RawQuery, in.Headers, signed, payload,
	)
	if err != nil {
		t.Fatalf("BuildCanonicalRequest() error = %v, want nil", err)
	}

	sig := Sign(vectorSecret, timestamp, scope, canonical)
	in.Headers["Authorization"] = []string{fmt.Sprintf(
		"%s Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		Algorithm, vectorKeyID, scope.String(), strings.Join(signed, ";"), sig,
	)}
	return in
}

func s3Input() Input {
	return Input{
		Method:   "GET",
		Path:     "/photos/2026/cover.jpg",
		RawQuery: "list-type=2&prefix=2026",
		Headers: map[string][]string{
			"Host":                 {"127.0.0.1:9000"},
			"X-Amz-Date":           {vectorDate},
			"X-Amz-Content-Sha256": {EmptyPayloadHash},
		},
	}
}

func TestVerifyAWSTestSuiteVector(t *testing.T) {
	t.Parallel()

	vec := vectors()[0]
	in := Input{
		Method:      vec.method,
		Path:        vec.path,
		RawQuery:    vec.query,
		Headers:     vec.headers,
		PayloadHash: vec.payloadHash,
	}
	sig := Sign(vectorSecret, vectorDate, vectorScope, vec.wantRequest)
	in.Headers["Authorization"] = []string{fmt.Sprintf(
		"%s Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		Algorithm, vectorKeyID, vectorScope.String(), strings.Join(vec.signed, ";"), sig,
	)}

	got, err := Verify(in, lookupVectorSecret, VerifyOptions{
		Region:  vectorScope.Region,
		Service: vectorScope.Service,
		Now:     vectorTime,
	})
	if err != nil {
		t.Fatalf("Verify() error = %v, want nil", err)
	}
	if got.AccessKeyID != vectorKeyID {
		t.Errorf("AccessKeyID = %q, want %q", got.AccessKeyID, vectorKeyID)
	}
	if got.Scope != vectorScope {
		t.Errorf("Scope = %+v, want %+v", got.Scope, vectorScope)
	}
}

func TestVerifyAcceptsS3Request(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	signed := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	in := signInput(t, s3Input(), signed, scope)

	got, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime})
	if err != nil {
		t.Fatalf("Verify() error = %v, want nil", err)
	}
	if got.AccessKeyID != vectorKeyID {
		t.Errorf("AccessKeyID = %q, want %q", got.AccessKeyID, vectorKeyID)
	}
}

func TestVerifyRejectsTamperedSignature(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := signInput(t, s3Input(), []string{"host", "x-amz-content-sha256", "x-amz-date"}, scope)

	auth := in.Headers["Authorization"][0]
	last := auth[len(auth)-1]
	replacement := byte('0')
	if last == '0' {
		replacement = '1'
	}
	in.Headers["Authorization"][0] = auth[:len(auth)-1] + string(replacement)

	if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime}); !errors.Is(err, ErrSignatureMismatch) {
		t.Errorf("Verify() error = %v, want ErrSignatureMismatch", err)
	}
}

func TestVerifyRejectsTamperedPath(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := signInput(t, s3Input(), []string{"host", "x-amz-content-sha256", "x-amz-date"}, scope)
	in.Path = "/photos/other.jpg"

	if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime}); !errors.Is(err, ErrSignatureMismatch) {
		t.Errorf("Verify() error = %v, want ErrSignatureMismatch", err)
	}
}

func TestVerifyRegionRule(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-west-2", Service: ServiceS3}
	in := signInput(t, s3Input(), []string{"host", "x-amz-content-sha256", "x-amz-date"}, scope)

	_, err := Verify(in, lookupVectorSecret, VerifyOptions{Region: "us-east-1", Now: vectorTime})
	if !errors.Is(err, ErrRegionMismatch) {
		t.Errorf("Verify() error = %v, want ErrRegionMismatch", err)
	}
	if code := Code(err); code != "AuthorizationHeaderMalformed" {
		t.Errorf("Code() = %q, want AuthorizationHeaderMalformed", code)
	}
}

func TestVerifyServiceMismatch(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: "service"}
	in := signInput(t, s3Input(), []string{"host", "x-amz-content-sha256", "x-amz-date"}, scope)

	if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime}); !errors.Is(err, ErrServiceMismatch) {
		t.Errorf("Verify() error = %v, want ErrServiceMismatch", err)
	}
}

func TestVerifyRequiresSignedHost(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := signInput(t, s3Input(), []string{"x-amz-content-sha256", "x-amz-date"}, scope)

	if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime}); !errors.Is(err, ErrMissingHost) {
		t.Errorf("Verify() error = %v, want ErrMissingHost", err)
	}
}

func TestVerifyClockSkew(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := signInput(t, s3Input(), []string{"host", "x-amz-content-sha256", "x-amz-date"}, scope)

	for _, now := range []time.Time{
		vectorTime.Add(DefaultMaxSkew + time.Second),
		vectorTime.Add(-DefaultMaxSkew - time.Second),
	} {
		if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: now}); !errors.Is(err, ErrClockSkew) {
			t.Errorf("Verify(now=%s) error = %v, want ErrClockSkew", now, err)
		}
	}
}

func TestVerifyUnknownAccessKey(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := signInput(t, s3Input(), []string{"host", "x-amz-content-sha256", "x-amz-date"}, scope)

	_, err := Verify(in, func(string) (string, bool) { return "", false }, VerifyOptions{Now: vectorTime})
	if !errors.Is(err, ErrUnknownAccessKey) {
		t.Errorf("Verify() error = %v, want ErrUnknownAccessKey", err)
	}
	if code := Code(err); code != "InvalidAccessKeyId" {
		t.Errorf("Code() = %q, want InvalidAccessKeyId", code)
	}
}

func TestVerifyMissingAuthorization(t *testing.T) {
	t.Parallel()

	if _, err := Verify(s3Input(), lookupVectorSecret, VerifyOptions{Now: vectorTime}); !errors.Is(err, ErrMissingAuthorization) {
		t.Errorf("Verify() error = %v, want ErrMissingAuthorization", err)
	}
}

func TestVerifyMissingPayloadHash(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := s3Input()
	delete(in.Headers, "X-Amz-Content-Sha256")
	in = signInput(t, in, []string{"host", "x-amz-date"}, scope)

	if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime}); !errors.Is(err, ErrMissingPayloadHash) {
		t.Errorf("Verify() error = %v, want ErrMissingPayloadHash", err)
	}
}

func TestVerifyRequiresSignedPayloadHash(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := signInput(t, s3Input(), []string{"host", "x-amz-date"}, scope)

	if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime}); !errors.Is(err, ErrUnsignedPayload) {
		t.Errorf("Verify() error = %v, want ErrUnsignedPayload", err)
	}
}

func TestVerifyRequiresSignedTimestamp(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := signInput(t, s3Input(), []string{"host", "x-amz-content-sha256"}, scope)

	if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime}); !errors.Is(err, ErrUnsignedTimestamp) {
		t.Errorf("Verify() error = %v, want ErrUnsignedTimestamp", err)
	}
}

func TestVerifyAcceptsDateHeader(t *testing.T) {
	t.Parallel()

	scope := Scope{Date: "20150830", Region: "us-east-1", Service: ServiceS3}
	in := Input{
		Method: "GET",
		Path:   "/",
		Headers: map[string][]string{
			"Host":                 {"example.amazonaws.com"},
			"Date":                 {"Sun, 30 Aug 2015 12:36:00 GMT"},
			"X-Amz-Content-Sha256": {EmptyPayloadHash},
		},
	}
	in = signInput(t, in, []string{"date", "host", "x-amz-content-sha256"}, scope)

	if _, err := Verify(in, lookupVectorSecret, VerifyOptions{Now: vectorTime}); err != nil {
		t.Fatalf("Verify() error = %v, want nil", err)
	}
}

func TestParseAuthorization(t *testing.T) {
	t.Parallel()

	const valid = "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, " +
		"SignedHeaders=host;x-amz-date, " +
		"Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"

	auth, err := ParseAuthorization(valid)
	if err != nil {
		t.Fatalf("ParseAuthorization() error = %v, want nil", err)
	}
	if auth.AccessKeyID != "AKIDEXAMPLE" {
		t.Errorf("AccessKeyID = %q, want %q", auth.AccessKeyID, "AKIDEXAMPLE")
	}
	if auth.Scope != vectorScope {
		t.Errorf("Scope = %+v, want %+v", auth.Scope, vectorScope)
	}
	if got := auth.SignedHeadersValue(); got != "host;x-amz-date" {
		t.Errorf("SignedHeadersValue() = %q, want %q", got, "host;x-amz-date")
	}
}

func TestParseAuthorizationRejectsMalformedHeaders(t *testing.T) {
	t.Parallel()

	const sig = "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"

	tests := []struct {
		name   string
		header string
	}{
		{"empty", ""},
		{"wrong algorithm", "AWS4-HMAC-SHA1 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=host, Signature=" + sig},
		{"no credential", "AWS4-HMAC-SHA256 SignedHeaders=host, Signature=" + sig},
		{"no signature", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=host"},
		{"no signed headers", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, Signature=" + sig},
		{"short credential", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3, SignedHeaders=host, Signature=" + sig},
		{"bad terminator", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/other, SignedHeaders=host, Signature=" + sig},
		{"bad date", "AWS4-HMAC-SHA256 Credential=AKID/2015-08-30/us-east-1/s3/aws4_request, SignedHeaders=host, Signature=" + sig},
		{"empty region", "AWS4-HMAC-SHA256 Credential=AKID/20150830//s3/aws4_request, SignedHeaders=host, Signature=" + sig},
		{"uppercase signed header", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=Host, Signature=" + sig},
		{"unsorted signed headers", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=x-amz-date;host, Signature=" + sig},
		{"duplicate signed header", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=host;host, Signature=" + sig},
		{"empty signed header", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=host;;x-amz-date, Signature=" + sig},
		{"non-hex signature", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=host, Signature=zzzz"},
		{"short signature", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=host, Signature=abcd"},
		{"unknown field", "AWS4-HMAC-SHA256 Credential=AKID/20150830/us-east-1/s3/aws4_request, SignedHeaders=host, Signature=" + sig + ", Extra=1"},
		{"missing equals", "AWS4-HMAC-SHA256 Credential"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := ParseAuthorization(tt.header); !errors.Is(err, ErrMalformed) {
				t.Errorf("ParseAuthorization() error = %v, want ErrMalformed", err)
			}
		})
	}
}

func TestCanonicalQueryDecodesWireForm(t *testing.T) {
	t.Parallel()

	tests := []struct{ raw, want string }{
		{"", ""},
		{"next=a%2Bb%2Fc%3D", "next=a%2Bb%2Fc%3D"},
		{"a=b+c", "a=b%20c"},
		{"Param2=value2&Param1=value1", "Param1=value1&Param2=value2"},
		{"a=2&a=1", "a=1&a=2"},
		{"empty", "empty="},
	}

	for _, tt := range tests {
		if got := CanonicalQuery(tt.raw); got != tt.want {
			t.Errorf("CanonicalQuery(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestCodeMapsErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		err  error
		want string
	}{
		{nil, ""},
		{ErrUnknownAccessKey, "InvalidAccessKeyId"},
		{ErrSignatureMismatch, "SignatureDoesNotMatch"},
		{ErrMissingHost, "SignatureDoesNotMatch"},
		{ErrClockSkew, "RequestTimeTooSkewed"},
		{ErrRegionMismatch, "AuthorizationHeaderMalformed"},
		{ErrMalformed, "AuthorizationHeaderMalformed"},
	}

	for _, tt := range tests {
		if got := Code(tt.err); got != tt.want {
			t.Errorf("Code(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}
