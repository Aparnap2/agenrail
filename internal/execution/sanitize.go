package execution

import (
	"regexp"
	"strings"
)

var bearerRE = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)

// redactText replaces configured forbidden values and Bearer-shaped tokens
// with [REDACTED]. Used for every result/error/audit surface.
func (s *Service) redactText(text string) string {
	if text == "" {
		return text
	}
	out := text
	for _, secret := range s.forbiddenValues {
		if secret != "" {
			out = strings.ReplaceAll(out, secret, "[REDACTED]")
		}
	}
	out = bearerRE.ReplaceAllString(out, "Bearer [REDACTED]")
	return out
}

// redactValue deep-copies maps/slices/strings applying redactText.
func (s *Service) redactValue(value any) any {
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return s.redactText(v)
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = s.redactValue(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = s.redactValue(item)
		}
		return out
	default:
		return v
	}
}

// containsSecretMaterial reports whether value carries a configured
// forbidden value or a Bearer-shaped token (request-side fail-closed scan).
func (s *Service) containsSecretMaterial(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		for _, secret := range s.forbiddenValues {
			if secret != "" && strings.Contains(v, secret) {
				return true
			}
		}
		return bearerRE.MatchString(v)
	case map[string]any:
		for _, item := range v {
			if s.containsSecretMaterial(item) {
				return true
			}
		}
		return false
	case []any:
		for _, item := range v {
			if s.containsSecretMaterial(item) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// truncateSummary bounds stored/returned summaries.
func truncateSummary(text string, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes])
}
