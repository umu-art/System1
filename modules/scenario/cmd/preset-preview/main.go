//go:build presetpreview

// Local workbench with an isolated database and the normal validator and executor HTTP handlers.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"system1/scenario/internal/executor"
	"system1/scenario/internal/validator"
	"system1/scenario/internal/workflowhttp"
)

//go:embed examples.json catalog/*.json
var exampleFiles embed.FS

type examplesCatalog struct {
	Definitions []json.RawMessage `json:"definitions"`
	Scenarios   []json.RawMessage `json:"scenarios"`
}

func loadExamples() (examplesCatalog, error) {
	var result examplesCatalog
	files, err := fs.Glob(exampleFiles, "catalog/*.json")
	if err != nil {
		return result, err
	}
	for _, name := range append([]string{"examples.json"}, files...) {
		raw, err := exampleFiles.ReadFile(name)
		if err != nil {
			return result, err
		}
		var pack examplesCatalog
		if err := json.Unmarshal(raw, &pack); err != nil {
			return result, fmt.Errorf("%s: %w", name, err)
		}
		result.Definitions = append(result.Definitions, pack.Definitions...)
		result.Scenarios = append(result.Scenarios, pack.Scenarios...)
	}
	return result, nil
}

func main() {
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}
func serve() error {
	ctx := context.Background()
	db, err := workflowhttp.OpenDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	var name string
	if err := db.QueryRow(ctx, "select current_database()").Scan(&name); err != nil {
		return err
	}
	if name != "system1_preset_preview" {
		return fmt.Errorf("preview requires database system1_preset_preview")
	}
	data, err := loadExamples()
	if err != nil {
		return err
	}
	examples, err := json.Marshal(data)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		for _, d := range data.Definitions {
			var key struct {
				Name    string
				Version int
			}
			if err := json.Unmarshal(d, &key); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "INSERT INTO workflow_validator.preset_versions VALUES($1,$2,$3) ON CONFLICT DO NOTHING", key.Name, key.Version, d)
			if err != nil {
				return err
			}
			var same bool
			if err := tx.QueryRow(ctx, "SELECT definition=$3::jsonb FROM workflow_validator.preset_versions WHERE preset_type=$1 AND version=$2", key.Name, key.Version, d).Scan(&same); err != nil {
				return err
			}
			if !same {
				return fmt.Errorf("preset %s@%d changed; increment its version", key.Name, key.Version)
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO owners.owners(id,email) VALUES('00000000-0000-0000-0000-000000000001','preview@example.invalid') ON CONFLICT DO NOTHING;
        INSERT INTO owners.services(id,owner_id,name) VALUES('00000000-0000-0000-0000-000000000101','00000000-0000-0000-0000-000000000001','Стенд пресетов') ON CONFLICT DO NOTHING`)
		return err
	})
	if err != nil {
		return err
	}
	catalog, err := validator.LoadCatalog("../../api/src/workflow-blocks.schema.yaml")
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/api/workflow-validator/", validator.NewServer(db, catalog))
	engine := executor.NewServer(db, nil)
	mux.Handle("/api/workflow-engine/", engine)
	registerPreviewDialog(mux, db, engine)
	mux.HandleFunc("GET /preview/examples", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(examples)
	})
	server := http.Server{Addr: "127.0.0.1:18163", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return server.ListenAndServe()
}
