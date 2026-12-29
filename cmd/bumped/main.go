package main

import (
	"log"
	"os"

	"github.com/jcardarelli/fancy-api/internal/server"
)

func main() {
	dbPath := os.Getenv("DB")
	if dbPath == "" {
		log.Fatalln("env var DB must be set and non-empty")
	}

	database, err := server.OpenDatabase(dbPath)
	if err != nil {
		log.Fatal("Error initializing database:", err)
	}
	defer database.Close()

	router, err := server.NewRouter(database)
	if err != nil {
		log.Fatal("Error setting up router:", err)
	}

	if err := router.Run("0.0.0.0:8083"); err != nil {
		log.Fatal("Error starting Gin server:", err)
	}
}
