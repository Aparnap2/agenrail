package main

import (
	"log"
	"net/http"

	_ "github.com/asg017/sqlite-vec-go-bindings/ncruces"
	_ "github.com/ncruces/go-sqlite3/driver"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func connect(dbPath string) (*dbx.DB, error) {
	dsn := "file:" + dbPath + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=journal_size_limit(200000000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-32000)"
	return dbx.Open("sqlite3", dsn)
}

func main() {
	migrations.Register(func(app core.App) error {
		_, err := app.DB().NewQuery(`CREATE TABLE IF NOT EXISTS p0_items (id TEXT PRIMARY KEY, note TEXT NOT NULL)`).Execute()
		return err
	}, func(app core.App) error {
		_, err := app.DB().NewQuery(`DROP TABLE IF EXISTS p0_items`).Execute()
		return err
	}, "p0_items.go")

	app := pocketbase.NewWithConfig(pocketbase.Config{
		DefaultDataDir:  "./pb_data",
		HideStartBanner: true,
		DBConnect:       connect,
	})

	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.Router.GET("/health", func(re *core.RequestEvent) error {
			return re.String(http.StatusOK, "ok")
		})
		se.Router.POST("/backup", func(re *core.RequestEvent) error {
			if err := re.App.CreateBackup(re.Request.Context(), "p0-backup.zip"); err != nil {
				return re.InternalServerError("backup failed", err)
			}
			return re.String(http.StatusOK, "backup ok")
		})
		se.Router.GET("/pragmas", func(re *core.RequestEvent) error {
			var mode string
			if err := re.App.DB().NewQuery(`PRAGMA journal_mode`).Row(&mode); err != nil {
				return re.InternalServerError("pragma failed", err)
			}
			var fk int
			_ = re.App.DB().NewQuery(`PRAGMA foreign_keys`).Row(&fk)
			return re.JSON(http.StatusOK, map[string]any{"journal_mode": mode, "foreign_keys": fk})
		})
		se.Router.GET("/vec", func(re *core.RequestEvent) error {
			var ver string
			if err := re.App.DB().NewQuery(`SELECT vec_version()`).Row(&ver); err != nil {
				return re.InternalServerError("vec failed", err)
			}
			return re.String(http.StatusOK, "vec="+ver)
		})
		se.Router.POST("/p0/items", func(re *core.RequestEvent) error {
			var body struct{ ID, Note string }
			if err := re.BindBody(&body); err != nil {
				return re.BadRequestError("bad body", err)
			}
			_, err := re.App.DB().NewQuery(`INSERT INTO p0_items (id, note) VALUES ({:id}, {:note})`).
				Bind(map[string]any{"id": body.ID, "note": body.Note}).Execute()
			if err != nil {
				return re.InternalServerError("insert failed", err)
			}
			return re.JSON(http.StatusCreated, map[string]any{"id": body.ID})
		})
		se.Router.GET("/p0/items/{id}", func(re *core.RequestEvent) error {
			var note string
			err := re.App.DB().NewQuery(`SELECT note FROM p0_items WHERE id = {:id}`).
				Bind(map[string]any{"id": re.Request.PathValue("id")}).Row(&note)
			if err != nil {
				return re.NotFoundError("not found", err)
			}
			return re.JSON(http.StatusOK, map[string]any{"id": re.Request.PathValue("id"), "note": note})
		})
		return se.Next()
	})

	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
}
