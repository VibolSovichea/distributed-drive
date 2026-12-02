package sigv4

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

const (
	vectorSecret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
	vectorKeyID  = "AKIDEXAMPLE"
	vectorDate   = "20150830T123600Z"
)

var vectorScope = Scope{Date: "20150830", Region: "us-east-1", Service: "service"}

type vector struct {
	name        string
	method      string
	path        string
	query       string
	headers     map[string][]string
	signed      []string
	payloadHash string
	wantRequest string
	wantSig     string
}

func vectors() []vector {
	form := sha256.Sum256([]byte("Param1=value1"))

	return []vector{
		{
			name:   "get-vanilla",
			method: "GET",
			path:   "/",
			headers: map[string][]string{
				"Host":       {"example.amazonaws.com"},
				"X-Amz-Date": {vectorDate},
			},
			signed:      []string{"host", "x-amz-date"},
			payloadHash: EmptyPayloadHash,
			wantRequest: "GET\n/\n\n" +
				"host:example.amazonaws.com\n" +
				"x-amz-date:20150830T123600Z\n\n" +
				"host;x-amz-date\n" +
				EmptyPayloadHash,
			wantSig: "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31",
		},
		{
			name:   "get-vanilla-query-order-key-case",
			method: "GET",
			path:   "/",
			query:  "Param2=value2&Param1=value1",
			headers: map[string][]string{
				"Host":       {"example.amazonaws.com"},
				"X-Amz-Date": {vectorDate},
			},
			signed:      []string{"host", "x-amz-date"},
			payloadHash: EmptyPayloadHash,
			wantRequest: "GET\n/\nParam1=value1&Param2=value2\n" +
				"host:example.amazonaws.com\n" +
				"x-amz-date:20150830T123600Z\n\n" +
				"host;x-amz-date\n" +
				EmptyPayloadHash,
			wantSig: "b97d918cfa904a5beff61c982a1b6f458b799221646efd99d3219ec94cdf2500",
		},
		{
			name:   "get-vanilla-query-order-value",
			method: "GET",
			path:   "/",
			query:  "Param1=value2&Param1=value1",
			headers: map[string][]string{
				"Host":       {"example.amazonaws.com"},
				"X-Amz-Date": {vectorDate},
			},
			signed:      []string{"host", "x-amz-date"},
			payloadHash: EmptyPayloadHash,
			wantRequest: "GET\n/\nParam1=value1&Param1=value2\n" +
				"host:example.amazonaws.com\n" +
				"x-amz-date:20150830T123600Z\n\n" +
				"host;x-amz-date\n" +
				EmptyPayloadHash,
			wantSig: "5772eed61e12b33fae39ee5e7012498b51d56abc0abb7c60486157bd471c4694",
		},
		{
			name:   "get-header-value-trim",
			method: "GET",
			path:   "/",
			headers: map[string][]string{
				"Host":       {"example.amazonaws.com"},
				"My-Header1": {" value1"},
				"My-Header2": {`"a   b   c"`},
				"X-Amz-Date": {vectorDate},
			},
			signed:      []string{"host", "my-header1", "my-header2", "x-amz-date"},
			payloadHash: EmptyPayloadHash,
			wantRequest: "GET\n/\n\n" +
				"host:example.amazonaws.com\n" +
				"my-header1:value1\n" +
				`my-header2:"a b c"` + "\n" +
				"x-amz-date:20150830T123600Z\n\n" +
				"host;my-header1;my-header2;x-amz-date\n" +
				EmptyPayloadHash,
			wantSig: "acc3ed3afb60bb290fc8d2dd0098b9911fcaa05412b367055dee359757a9c736",
		},
		{
			name:   "get-unreserved",
			method: "GET",
			path:   "/-._~0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz",
			headers: map[string][]string{
				"Host":       {"example.amazonaws.com"},
				"X-Amz-Date": {vectorDate},
			},
			signed:      []string{"host", "x-amz-date"},
			payloadHash: EmptyPayloadHash,
			wantRequest: "GET\n/-._~0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz\n\n" +
				"host:example.amazonaws.com\n" +
				"x-amz-date:20150830T123600Z\n\n" +
				"host;x-amz-date\n" +
				EmptyPayloadHash,
			wantSig: "07ef7494c76fa4850883e2b006601f940f8a34d404d0cfa977f52a65bbf5f24f",
		},
		{
			name:   "post-header-key-sort",
			method: "POST",
			path:   "/",
			headers: map[string][]string{
				"Host":       {"example.amazonaws.com"},
				"My-Header1": {"value1"},
				"X-Amz-Date": {vectorDate},
			},
			signed:      []string{"host", "my-header1", "x-amz-date"},
			payloadHash: EmptyPayloadHash,
			wantRequest: "POST\n/\n\n" +
				"host:example.amazonaws.com\n" +
				"my-header1:value1\n" +
				"x-amz-date:20150830T123600Z\n\n" +
				"host;my-header1;x-amz-date\n" +
				EmptyPayloadHash,
			wantSig: "c5410059b04c1ee005303aed430f6e6645f61f4dc9e1461ec8f8916fdf18852c",
		},
		{
			name:   "post-x-www-form-urlencoded",
			method: "POST",
			path:   "/",
			headers: map[string][]string{
				"Content-Type": {"application/x-www-form-urlencoded"},
				"Host":         {"example.amazonaws.com"},
				"X-Amz-Date":   {vectorDate},
			},
			signed:      []string{"content-type", "host", "x-amz-date"},
			payloadHash: hex.EncodeToString(form[:]),
			wantRequest: "POST\n/\n\n" +
				"content-type:application/x-www-form-urlencoded\n" +
				"host:example.amazonaws.com\n" +
				"x-amz-date:20150830T123600Z\n\n" +
				"content-type;host;x-amz-date\n" +
				hex.EncodeToString(form[:]),
			wantSig: "ff11897932ad3f4e8b18135d722051e5ac45fc38421b1da7b9d196a0fe09473a",
		},
	}
}

func TestCanonicalRequestVectors(t *testing.T) {
	t.Parallel()

	for _, vec := range vectors() {
		t.Run(vec.name, func(t *testing.T) {
			t.Parallel()

			got, err := BuildCanonicalRequest(
				vec.method, vec.path, vec.query, vec.headers, vec.signed, vec.payloadHash,
			)
			if err != nil {
				t.Fatalf("BuildCanonicalRequest() error = %v, want nil", err)
			}
			if got != vec.wantRequest {
				t.Errorf("canonical request mismatch\n--- got ---\n%s\n--- want ---\n%s",
					got, vec.wantRequest)
			}
		})
	}
}

func TestSignatureVectors(t *testing.T) {
	t.Parallel()

	for _, vec := range vectors() {
		t.Run(vec.name, func(t *testing.T) {
			t.Parallel()

			got := Sign(vectorSecret, vectorDate, vectorScope, vec.wantRequest)
			if got != vec.wantSig {
				t.Errorf("Sign() = %s, want %s", got, vec.wantSig)
			}
		})
	}
}

func TestStringToSignVector(t *testing.T) {
	t.Parallel()

	at := vectors()[1]
	got := StringToSign(vectorDate, vectorScope, at.wantRequest)

	want := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		vectorDate,
		"20150830/us-east-1/service/aws4_request",
		"816cd5b414d056048ba4f7c5386d6e0533120fb1fcfa93762cf0fc39e2cf19e0",
	}, "\n")

	if got != want {
		t.Errorf("StringToSign() =\n%s\nwant\n%s", got, want)
	}
}
