package main

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"

	_ "github.com/asg017/sqlite-vec-go-bindings/ncruces"
	_ "github.com/ncruces/go-sqlite3/driver"
)

func serialize(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}

func main() {
	dir, _ := os.MkdirTemp("", "vec-p0-*")
	defer os.RemoveAll(dir)
	dbPath := filepath.Join(dir, "test.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if _, err := db.Exec(`CREATE VIRTUAL TABLE vec_items USING vec0(embedding float[3])`); err != nil {
		log.Fatalf("create vec0: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO vec_items(rowid, embedding) VALUES (?, ?)`, 1, serialize([]float32{1, 0, 0})); err != nil {
		log.Fatalf("insert: %v", err)
	}
	rows, err := db.Query(`SELECT rowid, distance FROM vec_items WHERE embedding MATCH ? AND k = 1`, serialize([]float32{1, 0, 0}))
	if err != nil {
		log.Fatalf("query: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var dist float64
		if err := rows.Scan(&id, &dist); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("vec_match rowid=%d distance=%v\n", id, dist)
	}
	if err := rows.Err(); err != nil {
		log.Fatal(err)
	}
	var version string
	if err := db.QueryRow(`SELECT vec_version()`).Scan(&version); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("vec_version=%s\n", version)
}
