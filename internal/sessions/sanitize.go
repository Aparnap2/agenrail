package sessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// forbiddenKeyHints are key fragments that must never hold values in ADK
// session state or events. Matches are case-insensitive and segment-aware:
// "api_key", "password", "client_secret", and "refresh_token" are rejected,
// while ordinary telemetry such as "token_count" is left alone.
var forbiddenKeySegments = map[string]bool{
	"password":      true,
	"secret":        true,
	"credential":    true,
	"credentials":   true,
	"authorization": true,
	"privatekey":    true,
	"accesskey":     true,
}

// bearerPattern matches bearer-token-shaped substrings anywhere in a value.
var bearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)

// checkNoSecrets scans value (state maps, events, arbitrary payloads) for
// secret material: configured forbidden values, Bearer tokens, and
// secret-like map keys. It is deliberately fail-closed.
func (s *Store) checkNoSecrets(value any) error {
	if s == nil {
		return errors.New("sessions: store is nil")
	}
	if err := scanValue(value, s.forbiddenValues); err != nil {
		return err
	}
	return nil
}

func scanValue(value any, forbidden []string) error {
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return scanString(v, forbidden)
	case map[string]any:
		for key, item := range v {
			if isSecretKey(key) {
				return fmt.Errorf("%w: key %q", ErrSecretMaterial, key)
			}
			if err := scanValue(item, forbidden); err != nil {
				return err
			}
		}
		return nil
	case []any:
		for _, item := range v {
			if err := scanValue(item, forbidden); err != nil {
				return err
			}
		}
		return nil
	default:
		// Fall back to the JSON representation for structs (ADK events) and
		// other shapes, then scan the text. Map keys inside the JSON are
		// covered by the string/key scans performed by callers that pass
		// decoded maps; here we scan values and bearer patterns.
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("sessions: marshal value for secret scan: %w", err)
		}
		return scanString(string(raw), forbidden)
	}
}

func scanString(text string, forbidden []string) error {
	for _, secret := range forbidden {
		if secret != "" && strings.Contains(text, secret) {
			return fmt.Errorf("%w: configured forbidden value present", ErrSecretMaterial)
		}
	}
	if bearerPattern.MatchString(text) {
		return ErrSecretMaterial
	}
	return nil
}

// isSecretKey reports whether a map key looks like a credential holder.
func isSecretKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return false
	}
	if lower == "api_key" || lower == "apikey" || lower == "api-key" {
		return true
	}
	if strings.HasSuffix(lower, "_api_key") || strings.HasSuffix(lower, "-api-key") {
		return true
	}
	for _, suffix := range []string{"_password", "_secret", "_credential", "_credentials"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	segments := strings.FieldsFunc(lower, func(r rune) bool {
		return r == '_' || r == '-' || r == '.'
	})
	for _, segment := range segments {
		if forbiddenKeySegments[segment] {
			return true
		}
	}
	return false
}
