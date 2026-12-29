package main

import (
	"log"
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

	if err := router.Run("0.0.0.0:8083"); err != nil {
		log.Fatal("Error starting Gin server:", err)
	}
}
