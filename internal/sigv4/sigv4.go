// Package sigv4 implements the parts of AWS Signature Version 4 that the S3
// listener needs: canonicalisation, signature derivation, and header-form
// verification. It has no HTTP or router dependency; callers turn their request
// into an Input.
package sigv4

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	Algorithm = "AWS4-HMAC-SHA256"

	ServiceS3 = "s3"

	Terminator = "aws4_request"

	DefaultRegion = "us-east-1"

	timestampLayout = "20060102T150405Z"

	dateLayout = "20060102"
)

var (
	ErrMalformed            = errors.New("sigv4: malformed request")
	ErrMissingAuthorization = errors.New("sigv4: missing Authorization header")
	ErrMissingHost          = errors.New("sigv4: the host header must be signed")
	ErrMissingSignedHeader  = errors.New("sigv4: a signed header is missing from the request")
	ErrUnsignedTimestamp    = errors.New("sigv4: the request timestamp must be signed")
	ErrUnsignedPayload      = errors.New("sigv4: the payload hash header must be signed")
	ErrMissingPayloadHash   = errors.New("sigv4: the payload hash is missing")
	ErrClockSkew            = errors.New("sigv4: the request time is outside the allowed skew")
	ErrRegionMismatch       = errors.New("sigv4: the credential scope region does not match")
	ErrServiceMismatch      = errors.New("sigv4: the credential scope service does not match")
	ErrUnknownAccessKey     = errors.New("sigv4: unknown access key")
	ErrSignatureMismatch    = errors.New("sigv4: the signature does not match")
)

// Code maps a verification error to the S3 error code the API should return.
func Code(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrUnknownAccessKey):
		return "InvalidAccessKeyId"
	case errors.Is(err, ErrSignatureMismatch), errors.Is(err, ErrMissingHost):
		return "SignatureDoesNotMatch"
	case errors.Is(err, ErrClockSkew):
		return "RequestTimeTooSkewed"
	default:
		return "AuthorizationHeaderMalformed"
	}
}

// Scope is the credential scope that a signature was computed for.
type Scope struct {
	Date    string
	Region  string
	Service string
}

func (s Scope) String() string {
	return s.Date + "/" + s.Region + "/" + s.Service + "/" + Terminator
}

func (s Scope) validate() error {
	switch {
	case len(s.Date) != len(dateLayout) || !isDigits(s.Date):
		return fmt.Errorf("%w: credential date %q is not yyyyMMdd", ErrMalformed, s.Date)
	case s.Region == "":
		return fmt.Errorf("%w: region is empty", ErrMalformed)
	case s.Service == "":
		return fmt.Errorf("%w: service is empty", ErrMalformed)
	}
	return nil
}

// Authorization is a parsed AWS4-HMAC-SHA256 Authorization header.
type Authorization struct {
	AccessKeyID string

	Scope Scope

	SignedHeaders []string

	Signature string
}

func (a Authorization) SignedHeadersValue() string {
	return strings.Join(a.SignedHeaders, ";")
}

// ParseAuthorization parses
//
//	AWS4-HMAC-SHA256 Credential=AKID/20260101/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature=...
func ParseAuthorization(header string) (Authorization, error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return Authorization{}, fmt.Errorf("%w: empty Authorization header", ErrMalformed)
	}

	prefix := Algorithm + " "
	if !strings.HasPrefix(header, prefix) {
		return Authorization{}, fmt.Errorf("%w: only %s is supported", ErrMalformed, Algorithm)
	}

	var (
		auth     Authorization
		haveCred bool
		haveSign bool
	)

	for _, field := range strings.Split(header[len(prefix):], ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}

		name, value, ok := strings.Cut(field, "=")
		if !ok {
			return Authorization{}, fmt.Errorf("%w: field %q has no value", ErrMalformed, field)
		}
		name = strings.TrimSpace(name)
		value = strings.TrimSpace(value)

		switch name {
		case "Credential":
			accessKey, scope, err := parseCredential(value)
			if err != nil {
				return Authorization{}, err
			}
			auth.AccessKeyID = accessKey
			auth.Scope = scope
			haveCred = true

		case "SignedHeaders":
			signed, err := parseSignedHeaders(value)
			if err != nil {
				return Authorization{}, err
			}
			auth.SignedHeaders = signed

		case "Signature":
			if _, err := hex.DecodeString(value); err != nil {
				return Authorization{}, fmt.Errorf("%w: signature is not hex", ErrMalformed)
			}
			auth.Signature = strings.ToLower(value)
			haveSign = true

		default:
			return Authorization{}, fmt.Errorf("%w: unknown field %q", ErrMalformed, name)
		}
	}

	switch {
	case !haveCred || auth.AccessKeyID == "":
		return Authorization{}, fmt.Errorf("%w: credential is missing", ErrMalformed)
	case !haveSign:
		return Authorization{}, fmt.Errorf("%w: signature is missing", ErrMalformed)
	case len(auth.SignedHeaders) == 0:
		return Authorization{}, fmt.Errorf("%w: signed headers are missing", ErrMalformed)
	}
	if len(auth.Signature) != 64 {
		return Authorization{}, fmt.Errorf("%w: signature must be 32 bytes of hex", ErrMalformed)
	}

	return auth, nil
}

func parseCredential(value string) (string, Scope, error) {
	parts := strings.Split(value, "/")
	if len(parts) != 5 {
		return "", Scope{}, fmt.Errorf("%w: credential %q must have five parts", ErrMalformed, value)
	}

	accessKey := parts[0]
	scope := Scope{Date: parts[1], Region: parts[2], Service: parts[3]}
	if accessKey == "" {
		return "", Scope{}, fmt.Errorf("%w: access key is empty", ErrMalformed)
	}
	if parts[4] != Terminator {
		return "", Scope{}, fmt.Errorf("%w: credential must end in %q", ErrMalformed, Terminator)
	}
	if err := scope.validate(); err != nil {
		return "", Scope{}, err
	}
	return accessKey, scope, nil
}

func parseSignedHeaders(value string) ([]string, error) {
	names := strings.Split(value, ";")
	seen := make(map[string]bool, len(names))

	for _, name := range names {
		if name == "" {
			return nil, fmt.Errorf("%w: signed headers contain an empty name", ErrMalformed)
		}
		if name != strings.ToLower(name) {
			return nil, fmt.Errorf("%w: signed header %q must be lowercase", ErrMalformed, name)
		}
		if seen[name] {
			return nil, fmt.Errorf("%w: signed header %q is repeated", ErrMalformed, name)
		}
		seen[name] = true
	}

	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			return nil, fmt.Errorf("%w: signed headers must be sorted", ErrMalformed)
		}
	}
	return names, nil
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
