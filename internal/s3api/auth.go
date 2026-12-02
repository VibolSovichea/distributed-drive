package s3api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/sigv4"
)

// Principal is the account a verified request acts as.
type Principal struct {
	AccountID   string
	AccessKeyID string
}

type principalKey struct{}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}

// Authenticator turns an HTTP request into a principal or an error that
// classify knows how to render.
type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request) (Principal, error)
}

type SecretSource interface {
	Secret(ctx context.Context, accessKey string) (string, error)
}

type CredentialSource interface {
	GetCredential(ctx context.Context, accessKey string) (metadata.Credential, error)
}

// SigV4Authenticator verifies header-signed requests and adds the owning
// account to the request context.
type SigV4Authenticator struct {
	secrets     SecretSource
	credentials CredentialSource
	region      string
	now         func() time.Time
}

func NewSigV4Authenticator(secrets SecretSource, credentials CredentialSource, region string, now func() time.Time) *SigV4Authenticator {
	if region == "" {
		region = sigv4.DefaultRegion
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &SigV4Authenticator{
		secrets:     secrets,
		credentials: credentials,
		region:      region,
		now:         now,
	}
}

func (a *SigV4Authenticator) Authenticate(ctx context.Context, r *http.Request) (Principal, error) {
	headers := make(map[string][]string, len(r.Header)+1)
	for name, values := range r.Header {
		headers[name] = values
	}
	if r.Host != "" {
		headers["Host"] = []string{r.Host}
	}

	identity, err := sigv4.Verify(sigv4.Input{
		Method:   r.Method,
		Path:     r.URL.EscapedPath(),
		RawQuery: r.URL.RawQuery,
		Headers:  headers,
	}, func(accessKey string) (string, bool) {
		secret, err := a.secrets.Secret(ctx, accessKey)
		return secret, err == nil
	}, sigv4.VerifyOptions{
		Region:  a.region,
		Service: sigv4.ServiceS3,
		Now:     a.now(),
	})
	if err != nil {
		return Principal{}, err
	}

	credential, err := a.credentials.GetCredential(ctx, identity.AccessKeyID)
	if errors.Is(err, metadata.ErrNotFound) {
		return Principal{}, fmt.Errorf("%w: %s", sigv4.ErrUnknownAccessKey, identity.AccessKeyID)
	}
	if err != nil {
		return Principal{}, fmt.Errorf("s3api: load credential: %w", err)
	}
	if credential.Revoked() {
		return Principal{}, fmt.Errorf("%w: %s", sigv4.ErrUnknownAccessKey, identity.AccessKeyID)
	}
	if credential.AccountID == "" {
		return Principal{}, fmt.Errorf("%w: credential has no account", metadata.ErrInvalid)
	}

	return Principal{
		AccountID:   credential.AccountID,
		AccessKeyID: identity.AccessKeyID,
	}, nil
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := s.auth.Authenticate(r.Context(), r)
		if err != nil {
			s.writeError(w, r, err)
			return
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, principal)))
	})
}
