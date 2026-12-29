package main

import (
	"log"
	"net/http"
	"os"

	"github.com/jcardarelli/bumped/internal/server"
	"github.com/jcardarelli/bumped/internal/store"
)

func main() {
	dbPath := os.Getenv("DB")
	if dbPath == "" {
		log.Fatalln("env var DB must be set and non-empty")
	}

	restaurantStore, err := store.Open(dbPath)
	if err != nil {
		log.Fatal("Error initializing database:", err)
	}
	defer restaurantStore.Close()

	router, err := server.NewRouter(restaurantStore)
	if err != nil {
		log.Fatal("Error setting up router:", err)
	}

	if err := http.ListenAndServe("0.0.0.0:8083", router); err != nil {
		log.Fatal("Error starting HTTP server:", err)
	}
}
