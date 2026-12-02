package s3api

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"

	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	"github.com/VibolSovichea/distributed-drive/internal/object"
	"github.com/VibolSovichea/distributed-drive/internal/sigv4"
)

type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("s3api: %s: %s", e.code, e.message)
}

func newAPIError(status int, code, message string) *apiError {
	return &apiError{status: status, code: code, message: message}
}

func notImplemented() *apiError {
	return newAPIError(http.StatusNotImplemented, "NotImplemented",
		"A header you provided implies functionality that is not implemented.")
}

type errorEnvelope struct {
	XMLName   xml.Name `xml:"Error"`
	Code      string   `xml:"Code"`
	Message   string   `xml:"Message"`
	Resource  string   `xml:"Resource,omitempty"`
	RequestID string   `xml:"RequestId"`
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		s.logger.DebugContext(r.Context(), "s3 request cancelled", "path", r.URL.Path)
		return
	}

	apiErr := s.classify(err)
	body := errorEnvelope{
		Code:      apiErr.code,
		Message:   apiErr.message,
		Resource:  r.URL.Path,
		RequestID: requestIDFromContext(r.Context()),
	}

	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set(amzRequestIDHeader, body.RequestID)

	if r.Method == http.MethodHead {
		w.WriteHeader(apiErr.status)
		return
	}

	encoded, marshalErr := xml.Marshal(body)
	if marshalErr != nil {
		s.logger.ErrorContext(r.Context(), "encoding s3 error failed",
			"error", marshalErr, "code", apiErr.code)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	w.WriteHeader(apiErr.status)
	if _, writeErr := w.Write(append([]byte(xml.Header), encoded...)); writeErr != nil {
		s.logger.DebugContext(r.Context(), "writing s3 error failed", "error", writeErr)
	}
}

func (s *Server) classify(err error) *apiError {
	switch {
	case errors.Is(err, object.ErrNoSuchBucket), errors.Is(err, metadata.ErrNotFound):
		return newAPIError(http.StatusNotFound, "NoSuchBucket",
			"The specified bucket does not exist.")

	case errors.Is(err, object.ErrBucketNotEmpty):
		return newAPIError(http.StatusConflict, "BucketNotEmpty",
			"The bucket you tried to delete is not empty.")

	case errors.Is(err, object.ErrBucketAlreadyOwnedByYou):
		return newAPIError(http.StatusConflict, "BucketAlreadyOwnedByYou",
			"Your previous request to create the named bucket succeeded and you already own it.")

	case errors.Is(err, object.ErrBucketAlreadyExists), errors.Is(err, metadata.ErrConflict):
		return newAPIError(http.StatusConflict, "BucketAlreadyExists",
			"The requested bucket name is not available.")

	case errors.Is(err, object.ErrInvalidBucketName):
		return newAPIError(http.StatusBadRequest, "InvalidBucketName",
			"The specified bucket is not valid.")

	case errors.Is(err, metadata.ErrInvalid):
		return newAPIError(http.StatusBadRequest, "InvalidArgument",
			"Invalid argument.")

	case errors.Is(err, sigv4.ErrMissingAuthorization):
		return newAPIError(http.StatusForbidden, "AccessDenied", "Access Denied.")

	case errors.Is(err, sigv4.ErrUnknownAccessKey):
		return newAPIError(http.StatusForbidden, "InvalidAccessKeyId",
			"The AWS Access Key Id you provided does not exist in our records.")

	case errors.Is(err, sigv4.ErrSignatureMismatch), errors.Is(err, sigv4.ErrMissingHost):
		return newAPIError(http.StatusForbidden, "SignatureDoesNotMatch",
			"The request signature we calculated does not match the signature you provided.")

	case errors.Is(err, sigv4.ErrClockSkew):
		return newAPIError(http.StatusForbidden, "RequestTimeTooSkewed",
			"The difference between the request time and the current time is too large.")

	case errors.Is(err, context.DeadlineExceeded):
		return newAPIError(http.StatusInternalServerError, "InternalError",
			"We encountered an internal error. Please try again.")

	default:
		var apiErr *apiError
		if errors.As(err, &apiErr) {
			return apiErr
		}

		if isSigV4Malformed(err) {
			return newAPIError(http.StatusBadRequest, sigv4.Code(err),
				"The authorization header is malformed.")
		}

		s.logger.Error("s3 request failed", "error", err)
		return newAPIError(http.StatusInternalServerError, "InternalError",
			"We encountered an internal error. Please try again.")
	}
}

func isSigV4Malformed(err error) bool {
	for _, target := range []error{
		sigv4.ErrMalformed,
		sigv4.ErrMissingSignedHeader,
		sigv4.ErrUnsignedTimestamp,
		sigv4.ErrUnsignedPayload,
		sigv4.ErrMissingPayloadHash,
		sigv4.ErrRegionMismatch,
		sigv4.ErrServiceMismatch,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
