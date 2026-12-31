package main

import (
	"log"
	"net/http"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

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
	})

	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.Router.GET("/health", func(re *core.RequestEvent) error {
			return re.String(http.StatusOK, "ok")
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
