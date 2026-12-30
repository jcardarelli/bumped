package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/jcardarelli/bumped/libs/embed"
	"github.com/jcardarelli/bumped/apps/api/internal/server"
	"github.com/jcardarelli/bumped/libs/store"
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

	if mediaDir := os.Getenv("MEDIA_DIR"); mediaDir != "" {
		restaurantStore.SetMediaDir(mediaDir)
		log.Printf("Photo storage enabled (media dir %s)", mediaDir)
	}

	embedder, err := embed.FromEnv()
	if err != nil {
		log.Fatal("Error configuring embeddings:", err)
	}
	if embedder != nil {
		restaurantStore.SetEmbedder(embedder)
		log.Printf("Embeddings enabled (model %s); backfilling pending rows", embedder.Model())
		go func() {
			if err := restaurantStore.BackfillEmbeddings(context.Background(), 64); err != nil {
				log.Println("Error backfilling embeddings:", err)
				return
			}
			log.Println("Embedding backfill complete")
		}()
	}

	router, err := server.NewRouter(restaurantStore)
	if err != nil {
		log.Fatal("Error setting up router:", err)
	}

	if err := http.ListenAndServe("0.0.0.0:8083", router); err != nil {
		log.Fatal("Error starting HTTP server:", err)
	}
}
