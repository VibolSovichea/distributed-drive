package sigv4

import (
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"time"
)

// DefaultMaxSkew is the accepted difference between the request timestamp and
// the server clock.
const DefaultMaxSkew = 5 * time.Minute

// Input is a request described without any HTTP or router dependency. Path must
// be the escaped path as sent, and Headers must include host (the caller copies
// net/http's Request.Host into it).
type Input struct {
	Method      string
	Path        string
	RawQuery    string
	Headers     map[string][]string
	PayloadHash string
}

// VerifyOptions pins the values a signature must agree with.
type VerifyOptions struct {
	Region  string
	Service string
	Now     time.Time
	MaxSkew time.Duration
}

// SecretLookup returns the plaintext secret for an access key. ok is false when
// the key is unknown or revoked.
type SecretLookup func(accessKey string) (secret string, ok bool)

// Identity is what a verified request proves.
type Identity struct {
	AccessKeyID string
	Scope       Scope
}

// Verify checks a header-signed request.
func Verify(in Input, lookup SecretLookup, opts VerifyOptions) (Identity, error) {
	if opts.Region == "" {
		opts.Region = DefaultRegion
	}
	if opts.Service == "" {
		opts.Service = ServiceS3
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.MaxSkew <= 0 {
		opts.MaxSkew = DefaultMaxSkew
	}
	if lookup == nil {
		return Identity{}, fmt.Errorf("%w: no secret lookup was provided", ErrMalformed)
	}

	lower := lowerHeaders(in.Headers)

	authHeader := first(lower["authorization"])
	if authHeader == "" {
		return Identity{}, ErrMissingAuthorization
	}

	auth, err := ParseAuthorization(authHeader)
	if err != nil {
		return Identity{}, err
	}

	if auth.Scope.Service != opts.Service {
		return Identity{}, fmt.Errorf("%w: got %q, want %q",
			ErrServiceMismatch, auth.Scope.Service, opts.Service)
	}
	if auth.Scope.Region != opts.Region {
		return Identity{}, fmt.Errorf("%w: got %q, want %q",
			ErrRegionMismatch, auth.Scope.Region, opts.Region)
	}
	if !contains(auth.SignedHeaders, "host") {
		return Identity{}, ErrMissingHost
	}

	timestamp, timestampHeader, err := requestTime(lower, auth.SignedHeaders)
	if err != nil {
		return Identity{}, err
	}

	requestAt, err := parseTimestamp(timestampHeader, timestamp)
	if err != nil {
		return Identity{}, err
	}
	if got := requestAt.Format(dateLayout); got != auth.Scope.Date {
		return Identity{}, fmt.Errorf("%w: scope date %q does not match request date %q",
			ErrMalformed, auth.Scope.Date, got)
	}
	if delta := opts.Now.Sub(requestAt); delta > opts.MaxSkew || delta < -opts.MaxSkew {
		return Identity{}, fmt.Errorf("%w: request time %s is more than %s from %s",
			ErrClockSkew, requestAt.Format(time.RFC3339), opts.MaxSkew, opts.Now.Format(time.RFC3339))
	}

	payloadHash := in.PayloadHash
	if payloadHash == "" {
		headerHash := first(lower["x-amz-content-sha256"])
		if headerHash == "" {
			return Identity{}, ErrMissingPayloadHash
		}
		if !contains(auth.SignedHeaders, "x-amz-content-sha256") {
			return Identity{}, ErrUnsignedPayload
		}
		payloadHash = headerHash
	}

	canonical, err := BuildCanonicalRequest(
		in.Method, in.Path, in.RawQuery, in.Headers, auth.SignedHeaders, payloadHash,
	)
	if err != nil {
		return Identity{}, err
	}

	secret, ok := lookup(auth.AccessKeyID)
	if !ok {
		return Identity{}, fmt.Errorf("%w: %s", ErrUnknownAccessKey, auth.AccessKeyID)
	}

	want, err := hex.DecodeString(auth.Signature)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: signature is not hex", ErrMalformed)
	}
	got, err := hex.DecodeString(Sign(secret, timestamp, auth.Scope, canonical))
	if err != nil {
		return Identity{}, fmt.Errorf("%w: computed signature is not hex", ErrMalformed)
	}
	if subtle.ConstantTimeCompare(want, got) != 1 {
		return Identity{}, ErrSignatureMismatch
	}

	return Identity{AccessKeyID: auth.AccessKeyID, Scope: auth.Scope}, nil
}

func requestTime(lower map[string][]string, signedHeaders []string) (value, header string, err error) {
	if v := first(lower["x-amz-date"]); v != "" {
		if !contains(signedHeaders, "x-amz-date") {
			return "", "", fmt.Errorf("%w: x-amz-date", ErrUnsignedTimestamp)
		}
		return v, "x-amz-date", nil
	}

	if v := first(lower["date"]); v != "" {
		if !contains(signedHeaders, "date") {
			return "", "", fmt.Errorf("%w: date", ErrUnsignedTimestamp)
		}
		return v, "date", nil
	}

	return "", "", fmt.Errorf("%w: no x-amz-date or date header", ErrMalformed)
}

func parseTimestamp(header, value string) (time.Time, error) {
	if header == "x-amz-date" {
		t, err := time.Parse(timestampLayout, value)
		if err != nil {
			return time.Time{}, fmt.Errorf("%w: %q is not a SigV4 timestamp", ErrMalformed, value)
		}
		return t.UTC(), nil
	}

	for _, layout := range []string{time.RFC1123, time.RFC1123Z} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("%w: date header %q is not RFC1123", ErrMalformed, value)
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
