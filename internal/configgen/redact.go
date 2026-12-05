package configgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Redacted is the mask substituted for secrets.
const Redacted = "***REDACTED***"

var secretKeys = map[string]bool{
	"uuid":           true,
	"password":       true,
	"private_key":    true,
	"secret":         true,
	"pre_shared_key": true,
	"psk":            true,
	"token":          true,
	"password_hash":  true,
}

// RedactConfig masks credential-bearing fields of a rendered core config.
// Keys are matched case-insensitively; every string value carrying URL
// userinfo is masked too. The result is indented JSON.
func RedactConfig(cfg []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(cfg))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("configgen: redact: %w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("configgen: redact: trailing data after JSON value")
	}
	out, err := json.MarshalIndent(redactValue(doc), "", "  ")
	if err != nil {
		return nil, fmt.Errorf("configgen: redact: %w", err)
	}
	return out, nil
}

func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if secretKeys[strings.ToLower(k)] {
				t[k] = Redacted
				continue
			}
			t[k] = redactValue(val)
		}
		return t
	case []any:
		for i, val := range t {
			t[i] = redactValue(val)
		}
		return t
	case string:
		return redactUserinfo(t)
	default:
		return v
	}
}

func redactUserinfo(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" || u.User == nil {
		return s
	}
	prefix := u.Scheme + "://"
	rest := strings.TrimPrefix(s, prefix)
	at := strings.Index(rest, "@")
	if at < 0 {
		return s
	}
	return prefix + Redacted + rest[at:]
}
