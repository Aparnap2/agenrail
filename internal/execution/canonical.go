package execution

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DigestVersion identifies the canonical serialization rules below.
const DigestVersion = "canonical/v1"

// Canonicalize renders value in Agenrail canonical form (canonical/v1):
//
//   - object keys sorted lexicographically; members with null values dropped
//     (explicit null is defined to mean the same as an absent member, for
//     objects only; array elements are preserved verbatim);
//   - numbers normalized: integral values render without fractional part
//     (1, 1.0, "1.0" from JSON all render "1"); non-integral values use the
//     shortest round-trip decimal;
//   - strings are emitted as JSON strings over their exact UTF-8 bytes
//     (no Unicode normalization; invalid UTF-8 is an error);
//   - arrays keep their order; no insignificant whitespace.
//
// The same semantic payload therefore digests identically across Go map
// iteration order, int/float representation, and null-vs-absent spelling.
func Canonicalize(value any) (string, error) {
	var buf bytes.Buffer
	if err := writeCanonical(&buf, value); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func writeCanonical(buf *bytes.Buffer, value any) error {
	switch v := value.(type) {
	case nil:
		buf.WriteString("null")
		return nil
	case bool:
		if v {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case string:
		if !utf8.ValidString(v) {
			return fmt.Errorf("execution: string is not valid UTF-8")
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("execution: marshal string: %w", err)
		}
		buf.Write(raw)
		return nil
	case int:
		buf.WriteString(strconv.FormatInt(int64(v), 10))
		return nil
	case int8:
		buf.WriteString(strconv.FormatInt(int64(v), 10))
		return nil
	case int16:
		buf.WriteString(strconv.FormatInt(int64(v), 10))
		return nil
	case int32:
		buf.WriteString(strconv.FormatInt(int64(v), 10))
		return nil
	case int64:
		buf.WriteString(strconv.FormatInt(v, 10))
		return nil
	case uint:
		buf.WriteString(strconv.FormatUint(uint64(v), 10))
		return nil
	case uint8:
		buf.WriteString(strconv.FormatUint(uint64(v), 10))
		return nil
	case uint16:
		buf.WriteString(strconv.FormatUint(uint64(v), 10))
		return nil
	case uint32:
		buf.WriteString(strconv.FormatUint(uint64(v), 10))
		return nil
	case uint64:
		buf.WriteString(strconv.FormatUint(v, 10))
		return nil
	case float32:
		return writeCanonicalNumber(buf, float64(v))
	case float64:
		return writeCanonicalNumber(buf, v)
	case json.Number:
		return writeCanonicalJSONNumber(buf, string(v))
	case json.RawMessage:
		decoded, err := decodeJSONNumberAware(v)
		if err != nil {
			return err
		}
		return writeCanonical(buf, decoded)
	case []any:
		buf.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			if v[key] != nil { // null member == absent member (canonical/v1)
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, key); err != nil {
				return err
			}
			buf.WriteByte(':')
			if err := writeCanonical(buf, v[key]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
		return nil
	default:
		// Structs and other shapes: round-trip through JSON with
		// number-aware decoding, then canonicalize the decoded value.
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("execution: marshal value for canonicalization: %w", err)
		}
		decoded, err := decodeJSONNumberAware(raw)
		if err != nil {
			return err
		}
		return writeCanonical(buf, decoded)
	}
}

func writeCanonicalNumber(buf *bytes.Buffer, f float64) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("execution: non-finite number cannot be canonicalized")
	}
	// Integral values within the exact-integer range render as integers so
	// 1, 1.0, and float64(1) digest identically.
	const maxExactInt = float64(int64(1) << 53)
	if f == math.Trunc(f) && math.Abs(f) < maxExactInt {
		buf.WriteString(strconv.FormatInt(int64(f), 10))
		return nil
	}
	buf.WriteString(strconv.FormatFloat(f, 'f', -1, 64))
	return nil
}

func writeCanonicalJSONNumber(buf *bytes.Buffer, text string) error {
	if i, err := strconv.ParseInt(text, 10, 64); err == nil {
		buf.WriteString(strconv.FormatInt(i, 10))
		return nil
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return fmt.Errorf("execution: invalid JSON number %q", text)
	}
	return writeCanonicalNumber(buf, f)
}

func decodeJSONNumberAware(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("execution: decode JSON for canonicalization: %w", err)
	}
	return v, nil
}

// DigestInput is every execution-relevant field the approval bind covers.
type DigestInput struct {
	TenantID      string
	ToolName      string
	ToolVersion   string
	ConnectorID   string
	ArgsCanonical string
	SecretSlot    string
	SecretVersion string
	PolicyVersion string
	ExecParams    map[string]any // canonicalized before hashing
}

// ComputeDigest returns the SHA-256 hex digest (canonical/v1) of input.
// Fields are length-prefixed so no field-boundary ambiguity is possible.
func ComputeDigest(input DigestInput) (string, error) {
	execCanonical, err := Canonicalize(input.ExecParams)
	if err != nil {
		return "", err
	}
	var preimage strings.Builder
	writeField := func(s string) {
		fmt.Fprintf(&preimage, "%d:%s;", len(s), s)
	}
	writeField(DigestVersion)
	writeField(input.TenantID)
	writeField(input.ToolName)
	writeField(input.ToolVersion)
	writeField(input.ConnectorID)
	writeField(input.ArgsCanonical)
	writeField(input.SecretSlot)
	writeField(input.SecretVersion)
	writeField(input.PolicyVersion)
	writeField(execCanonical)
	sum := sha256.Sum256([]byte(preimage.String()))
	return hex.EncodeToString(sum[:]), nil
}
