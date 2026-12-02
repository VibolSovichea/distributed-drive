package sigv4

import (
	"strings"
	"testing"
)

func FuzzParseAuthorization(f *testing.F) {
	seeds := []string{
		"",
		" ",
		"AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, SignedHeaders=host;x-amz-date, Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31",
		"AWS4-HMAC-SHA256 Credential=A/1/us-east-1/s3/aws4_request, SignedHeaders=host, Signature=00",
		"AWS4-HMAC-SHA256 Credential=/, SignedHeaders=;, Signature==,",
		"AWS4-HMAC-SHA256 Credential=//a//, SignedHeaders=a;b, Signature=" + vectorSecret,
		"AWS4-HMAC-SHA256 ",
	}

	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, header string) {
		auth, err := ParseAuthorization(header)
		if err != nil {
			return
		}

		if auth.AccessKeyID == "" {
			t.Fatal("a parsed authorization has an empty access key")
		}
		if len(auth.Signature) != 64 {
			t.Fatalf("signature length = %d, want 64", len(auth.Signature))
		}
		if len(auth.SignedHeaders) == 0 {
			t.Fatal("a parsed authorization has no signed headers")
		}
		for i, name := range auth.SignedHeaders {
			if name == "" {
				t.Fatal("a parsed authorization has an empty signed header")
			}
			if i > 0 && auth.SignedHeaders[i-1] >= name {
				t.Fatalf("signed headers are not sorted and unique: %q", auth.SignedHeaders)
			}
		}
		if got, want := auth.SignedHeadersValue(), strings.Join(auth.SignedHeaders, ";"); got != want {
			t.Fatalf("SignedHeadersValue() = %q, want %q", got, want)
		}
	})
}
