// Package httpapi registers Agenrail's minimal Gate 1 HTTP surface.
package httpapi

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/Aparnap2/agenrail/internal/version"
	"github.com/Aparnap2/agenrail/web"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

const contentSecurityPolicy = "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'"

type healthResponse struct {
	Status  string `json:"status"`
	Service string `json:"service"`
}

// Bind mounts only the Gate 1 product routes. PocketBase's default REST/admin
// UI and installer routes are deliberately not registered.
func Bind(r *router.Router[*core.RequestEvent]) {
	r.BindFunc(securityHeaders)

	r.GET("/health", func(e *core.RequestEvent) error {
		return e.JSON(http.StatusOK, healthResponse{
			Status:  "ok",
			Service: version.ProductName,
		})
	})

	r.GET("/api/agenrail/v1/version", func(e *core.RequestEvent) error {
		return e.JSON(http.StatusOK, version.Get())
	})

	assets := web.DistDirFS

	// GET / is the SPA fallback. More specific routes above win in Go's ServeMux.
	r.GET("/", func(e *core.RequestEvent) error {
		return serveSPA(e, assets)
	})
}

func securityHeaders(e *core.RequestEvent) error {
	h := e.Response.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	return e.Next()
}

func serveSPA(e *core.RequestEvent, assets fs.FS) error {
	requestPath := e.Request.URL.Path
	name := strings.TrimPrefix(requestPath, "/")

	// Never serve the SPA shell for disabled PocketBase/admin/API namespaces.
	if name == "api" || strings.HasPrefix(name, "api/") || name == "_" || strings.HasPrefix(name, "_/") {
		return e.NotFoundError("not found", nil)
	}

	if name == "" {
		name = "index.html"
	}

	cleaned := path.Clean("/" + name)
	if cleaned == "/" {
		cleaned = "/index.html"
	}
	cleaned = strings.TrimPrefix(cleaned, "/")
	if !fs.ValidPath(cleaned) {
		return e.NotFoundError("not found", nil)
	}

	if _, err := fs.Stat(assets, cleaned); err != nil {
		// Missing files with an extension are genuine 404s; other paths are
		// client-side routes and receive the SPA shell.
		if path.Ext(cleaned) != "" {
			return e.NotFoundError("not found", nil)
		}
		cleaned = "index.html"
	}

	if err := e.FileFS(assets, cleaned); err != nil {
		if errors.Is(err, router.ErrFileNotFound) {
			return e.NotFoundError("not found", nil)
		}
		return err
	}
	return nil
}
