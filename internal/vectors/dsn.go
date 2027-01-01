package vectors

import (
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
)

// SQLitePragmas returns the ordered per-connection PRAGMAs used by the Gate 2
// ncruces experiment and the sqlite-vec adapter. The order matches PocketBase's
// default SQLite setup: busy timeout first, then WAL and the remaining
// connection settings.
func SQLitePragmas() []string {
	return []string{
		"busy_timeout(10000)",
		"journal_mode(WAL)",
		"journal_size_limit(200000000)",
		"synchronous(NORMAL)",
		"foreign_keys(ON)",
		"temp_store(MEMORY)",
		"cache_size(-32000)",
	}
}

// FileDSN builds a SQLite file: URI for path with ordered _pragma query
// parameters. It never concatenates raw paths and pragmas: path bytes are
// percent-encoded according to SQLite URI rules and query values are encoded
// through net/url.
func FileDSN(path string, pragmas ...string) (string, error) {
	return fileDSNForOS(path, runtime.GOOS, pragmas...)
}

func fileDSNForOS(path, goos string, pragmas ...string) (string, error) {
	uri, err := fileURIForOS(path, goos)
	if err != nil {
		return "", err
	}
	if len(pragmas) == 0 {
		return uri, nil
	}
	query := url.Values{"_pragma": append([]string(nil), pragmas...)}
	return uri + "?" + query.Encode(), nil
}

func fileURIForOS(path, goos string) (string, error) {
	if path == "" {
		return "", errors.New("sqlite path must not be empty")
	}
	if strings.ContainsRune(path, '\x00') {
		return "", errors.New("sqlite path must not contain NUL bytes")
	}

	if goos == "windows" {
		return windowsFileURI(path)
	}
	return "file:" + escapeURIPath(path), nil
}

func windowsFileURI(path string) (string, error) {
	normalized := strings.ReplaceAll(path, `\`, "/")

	// UNC path: //server/share/... becomes file://server/share/...
	if strings.HasPrefix(normalized, "//") {
		rest := strings.TrimLeft(normalized, "/")
		host, tail, found := strings.Cut(rest, "/")
		if !found || host == "" || tail == "" {
			return "", fmt.Errorf("invalid UNC sqlite path %q", path)
		}
		return "file://" + escapeURIHost(host) + "/" + escapeURIPath(tail), nil
	}

	normalized = collapseSlashes(normalized)

	if len(normalized) >= 2 && isASCIIAlpha(normalized[0]) && normalized[1] == ':' {
		if len(normalized) >= 3 && normalized[2] == '/' {
			// Absolute drive path: C:/dir/file.db -> file:/C:/dir/file.db
			return "file:/" + escapeURIPath(normalized), nil
		}
		// SQLite cannot represent a drive-relative Windows path directly as a
		// URI pathname; callers must resolve it to an absolute path first.
		return "", fmt.Errorf("drive-relative Windows sqlite path %q must be resolved to an absolute path", path)
	}

	if strings.HasPrefix(normalized, "/") {
		return "file:" + escapeURIPath(normalized), nil
	}
	return "file:" + escapeURIPath(normalized), nil
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func collapseSlashes(s string) string {
	if !strings.Contains(s, "//") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	prevSlash := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '/' {
			if prevSlash {
				continue
			}
			prevSlash = true
		} else {
			prevSlash = false
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func escapeURIHost(host string) string {
	return escapeURIPath(host)
}

// escapeURIPath percent-encodes every byte outside the RFC 3986 unreserved set
// plus "/" and ":". Keeping "/" preserves path structure; keeping ":" lets a
// Windows drive prefix remain in the canonical /C:/ form. In particular "%",
// "#", "?", spaces, and all non-ASCII UTF-8 bytes are encoded so SQLite cannot
// misinterpret them as URI syntax.
func escapeURIPath(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if isUnreserved(ch) || ch == '/' || ch == ':' {
			b.WriteByte(ch)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[ch>>4])
		b.WriteByte(hex[ch&0x0f])
	}
	return b.String()
}

func isUnreserved(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') ||
		(ch >= 'A' && ch <= 'Z') ||
		(ch >= '0' && ch <= '9') ||
		ch == '-' || ch == '.' || ch == '_' || ch == '~'
}
