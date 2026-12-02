package s3api

import (
	"encoding/xml"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

const s3Namespace = "http://s3.amazonaws.com/doc/2006-03-01/"

type ownerXML struct {
	ID          string `xml:"ID"`
	DisplayName string `xml:"DisplayName"`
}

type bucketXML struct {
	Name         string `xml:"Name"`
	CreationDate string `xml:"CreationDate"`
}

type bucketListXML struct {
	Bucket []bucketXML `xml:"Bucket"`
}

type listAllMyBucketsResultXML struct {
	XMLName xml.Name      `xml:"ListAllMyBucketsResult"`
	Xmlns   string        `xml:"xmlns,attr"`
	Owner   ownerXML      `xml:"Owner"`
	Buckets bucketListXML `xml:"Buckets"`
}

type locationXML struct {
	XMLName xml.Name `xml:"Location"`
	Value   string   `xml:",chardata"`
}

func (s *Server) handleListBuckets(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		s.writeError(w, r, newAPIError(http.StatusForbidden, "AccessDenied", "Access Denied."))
		return
	}

	buckets, err := s.buckets.List(r.Context(), principal.AccountID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	result := listAllMyBucketsResultXML{
		Xmlns: s3Namespace,
		Owner: ownerXML{ID: principal.AccountID, DisplayName: principal.AccountID},
	}
	result.Buckets.Bucket = make([]bucketXML, 0, len(buckets))
	for _, bucket := range buckets {
		result.Buckets.Bucket = append(result.Buckets.Bucket, bucketXML{
			Name:         bucket.BucketName,
			CreationDate: bucket.CreatedAt.UTC().Format(time.RFC3339),
		})
	}

	s.writeXML(w, r, http.StatusOK, result)
}

func (s *Server) handleCreateBucket(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		s.writeError(w, r, newAPIError(http.StatusForbidden, "AccessDenied", "Access Denied."))
		return
	}

	name := chi.URLParam(r, "bucket")
	if _, err := s.buckets.Create(r.Context(), principal.AccountID, name); err != nil {
		s.writeError(w, r, err)
		return
	}

	w.Header().Set("Location", "/"+name)
	s.writeXML(w, r, http.StatusOK, locationXML{Value: "/" + name})
}

func (s *Server) handleHeadBucket(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		s.writeError(w, r, newAPIError(http.StatusForbidden, "AccessDenied", "Access Denied."))
		return
	}

	if _, err := s.buckets.Get(r.Context(), principal.AccountID, chi.URLParam(r, "bucket")); err != nil {
		s.writeError(w, r, err)
		return
	}

	w.Header().Set("x-amz-bucket-region", s.region)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleDeleteBucket(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		s.writeError(w, r, newAPIError(http.StatusForbidden, "AccessDenied", "Access Denied."))
		return
	}

	if err := s.buckets.Delete(r.Context(), principal.AccountID, chi.URLParam(r, "bucket")); err != nil {
		s.writeError(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleNotImplemented(w http.ResponseWriter, r *http.Request) {
	s.writeError(w, r, notImplemented())
}

func (s *Server) writeXML(w http.ResponseWriter, r *http.Request, status int, v any) {
	body, err := xml.Marshal(v)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "encoding s3 response failed",
			"error", err, "path", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set(amzRequestIDHeader, requestIDFromContext(r.Context()))
	w.WriteHeader(status)

	if _, err := w.Write(append([]byte(xml.Header), body...)); err != nil {
		s.logger.DebugContext(r.Context(), "writing s3 response failed", "error", err)
	}
}
