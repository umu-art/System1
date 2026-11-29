package main

import (
	"context"
	"log"

	"system1/scenario/internal/executor"
	"system1/scenario/internal/workflowhttp"
)

func main() {
	if err := start(); err != nil {
		log.Fatal(err)
	}
}

func start() error {
	db, err := workflowhttp.OpenDB(context.Background())
	if err != nil {
		return err
	}
	defer db.Close()

	return workflowhttp.Serve(executor.NewServer(db, workflowhttp.Env("S1_ENV", "local")))
}
