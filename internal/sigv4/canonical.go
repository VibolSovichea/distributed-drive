package sigv4

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// CanonicalRequest assembles the canonical request from already-canonical
// components.
func CanonicalRequest(method, canonicalURI, canonicalQuery, canonicalHeaders, signedHeaders, payloadHash string) string {
	var b strings.Builder

	b.WriteString(method)
	b.WriteByte('\n')
	b.WriteString(canonicalURI)
	b.WriteByte('\n')
	b.WriteString(canonicalQuery)
	b.WriteByte('\n')
	b.WriteString(canonicalHeaders)
	b.WriteByte('\n')
	b.WriteString(signedHeaders)
	b.WriteByte('\n')
	b.WriteString(payloadHash)

	return b.String()
}

// BuildCanonicalRequest canonicalises the request components and assembles the
// canonical request. Path must be the escaped path exactly as it appears on the
// wire (net/url's EscapedPath), because S3 signs the path it receives.
func BuildCanonicalRequest(method, path, rawQuery string, headers map[string][]string, signedHeaders []string, payloadHash string) (string, error) {
	canonicalHeaders, err := CanonicalHeaders(headers, signedHeaders)
	if err != nil {
		return "", err
	}

	return CanonicalRequest(
		method,
		CanonicalURI(path),
		CanonicalQuery(rawQuery),
		canonicalHeaders,
		strings.Join(signedHeaders, ";"),
		payloadHash,
	), nil
}

// CanonicalURI returns the path in the form S3 expects. Callers pass the escaped
// path, so this only supplies the root default and a leading slash.
func CanonicalURI(path string) string {
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		return "/" + path
	}
	return path
}

// CanonicalQuery decodes each component to its octets, re-encodes it with the
// AWS rules, then sorts by encoded name and value. This makes a wire query built
// by url.Values.Encode and one written by an SDK canonicalise identically.
func CanonicalQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}

	type pair struct{ name, value string }

	parts := strings.Split(rawQuery, "&")
	pairs := make([]pair, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}

		name, value, _ := strings.Cut(part, "=")
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}
		if decoded, err := url.QueryUnescape(value); err == nil {
			value = decoded
		}

		pairs = append(pairs, pair{
			name:  uriEncode(name, true),
			value: uriEncode(value, true),
		})
	}

	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].name != pairs[j].name {
			return pairs[i].name < pairs[j].name
		}
		return pairs[i].value < pairs[j].value
	})

	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(p.name)
		b.WriteByte('=')
		b.WriteString(p.value)
	}
	return b.String()
}

// CanonicalHeaders renders the signed headers as "name:value\n" lines in the
// order given. Header names are matched case-insensitively.
func CanonicalHeaders(headers map[string][]string, signedHeaders []string) (string, error) {
	lower := lowerHeaders(headers)

	var b strings.Builder
	for _, name := range signedHeaders {
		values, ok := lower[name]
		if !ok || len(values) == 0 {
			return "", fmt.Errorf("%w: %q", ErrMissingSignedHeader, name)
		}

		cleaned := make([]string, len(values))
		for i, value := range values {
			cleaned[i] = collapseSpaces(value)
		}

		b.WriteString(name)
		b.WriteByte(':')
		b.WriteString(strings.Join(cleaned, ","))
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func lowerHeaders(headers map[string][]string) map[string][]string {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	lower := make(map[string][]string, len(headers))
	for _, key := range keys {
		name := strings.ToLower(strings.TrimSpace(key))
		lower[name] = append(lower[name], headers[key]...)
	}
	return lower
}

func collapseSpaces(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func uriEncode(value string, encodeSlash bool) string {
	const upperHex = "0123456789ABCDEF"

	var b strings.Builder
	b.Grow(len(value))

	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'A' && c <= 'Z',
			c >= 'a' && c <= 'z',
			c >= '0' && c <= '9',
			c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(upperHex[c>>4])
			b.WriteByte(upperHex[c&0x0f])
		}
	}
	return b.String()
}
