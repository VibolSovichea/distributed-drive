package sigv4

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// EmptyPayloadHash is the SHA-256 of a zero-length body.
const EmptyPayloadHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// StringToSign builds the AWS4-HMAC-SHA256 string-to-sign.
func StringToSign(timestamp string, scope Scope, canonicalRequest string) string {
	sum := sha256.Sum256([]byte(canonicalRequest))
	return Algorithm + "\n" +
		timestamp + "\n" +
		scope.String() + "\n" +
		hex.EncodeToString(sum[:])
}

// DeriveSigningKey derives the SigV4 signing key for a secret and scope.
func DeriveSigningKey(secret, date, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(date))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte(service))
	return hmacSHA256(kService, []byte(Terminator))
}

// Sign returns the lowercase hex signature for a canonical request.
func Sign(secret, timestamp string, scope Scope, canonicalRequest string) string {
	key := DeriveSigningKey(secret, scope.Date, scope.Region, scope.Service)
	return hex.EncodeToString(hmacSHA256(key, []byte(StringToSign(timestamp, scope, canonicalRequest))))
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}
