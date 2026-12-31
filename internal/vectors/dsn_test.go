package vectors

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestA13FileURIForOS(t *testing.T) {
	tests := []struct {
		name string
		os   string
		path string
		want string
	}{
		{
			name: "unix absolute",
			os:   "linux",
			path: "/srv/agenrail/data.db",
			want: "file:/srv/agenrail/data.db",
		},
		{
			name: "unix relative",
			os:   "linux",
			path: "./agenrail_data/data.db",
			want: "file:./agenrail_data/data.db",
		},
		{
			name: "unix special characters",
			os:   "linux",
			path: "/tmp/a b/100% #1?q%.db",
			want: "file:/tmp/a%20b/100%25%20%231%3Fq%25.db",
		},
		{
			name: "unix unicode",
			os:   "linux",
			path: "/tmp/数据-α.db",
			want: "file:/tmp/%E6%95%B0%E6%8D%AE-%CE%B1.db",
		},
		{
			name: "windows drive with backslashes and special characters",
			os:   "windows",
			path: `C:\Program Files\Agenrail\data #1?.db`,
			want: "file:/C:/Program%20Files/Agenrail/data%20%231%3F.db",
		},
		{
			name: "windows drive with forward slashes",
			os:   "windows",
			path: `C:/already/slash.db`,
			want: "file:/C:/already/slash.db",
		},
		{
			name: "windows relative",
			os:   "windows",
			path: `data\local.db`,
			want: "file:data/local.db",
		},
		{
			name: "windows UNC backslashes",
			os:   "windows",
			path: `\\server\share\dir\a b.db`,
			want: "file://server/share/dir/a%20b.db",
		},
		{
			name: "windows UNC forward slashes",
			os:   "windows",
			path: `//server/share/file.db`,
			want: "file://server/share/file.db",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := fileURIForOS(tt.path, tt.os)
			if err != nil {
				t.Fatalf("fileURIForOS(%q, %q) error = %v", tt.path, tt.os, err)
			}
			if got != tt.want {
				t.Fatalf("fileURIForOS(%q, %q) = %q, want %q", tt.path, tt.os, got, tt.want)
			}
		})
	}
}

func TestA13FileURIRejectsUnsafeOrUnsupportedPaths(t *testing.T) {
	tests := []struct {
		name string
		os   string
		path string
	}{
		{name: "empty", os: "linux", path: ""},
		{name: "nul byte", os: "linux", path: "/tmp/bad\x00.db"},
		{name: "windows drive relative", os: "windows", path: `C:relative.db`},
		{name: "windows incomplete UNC", os: "windows", path: `\\server`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := fileURIForOS(tt.path, tt.os); err == nil {
				t.Fatalf("fileURIForOS(%q, %q) = %q, want error", tt.path, tt.os, got)
			}
		})
	}
}

func TestA13FileDSNEncodesPragmasInOrder(t *testing.T) {
	pragmas := SQLitePragmas()
	dsn, err := fileDSNForOS("/tmp/a b/data.db", "linux", pragmas...)
	if err != nil {
		t.Fatalf("fileDSNForOS() error = %v", err)
	}
	if !strings.HasPrefix(dsn, "file:/tmp/a%20b/data.db?") {
		t.Fatalf("DSN %q does not start with encoded file URI", dsn)
	}

	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", dsn, err)
	}
	if got := parsed.Query()["_pragma"]; !reflect.DeepEqual(got, pragmas) {
		t.Fatalf("parsed _pragma = %v, want %v", got, pragmas)
	}
	if got := parsed.Query().Get("_pragma"); got != pragmas[0] {
		t.Fatalf("first _pragma = %q, want %q", got, pragmas[0])
	}

	plain, err := fileDSNForOS("/tmp/plain.db", "linux")
	if err != nil {
		t.Fatalf("fileDSNForOS() without pragmas error = %v", err)
	}
	if plain != "file:/tmp/plain.db" {
		t.Fatalf("plain DSN = %q, want file:/tmp/plain.db", plain)
	}
}
