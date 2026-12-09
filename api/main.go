package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/TheLuQ/eChart-backend/api/router"
	"github.com/TheLuQ/eChart-backend/auth"
	"github.com/TheLuQ/eChart-backend/firestore"
)

func main() {
	ctx := context.Background()
	if emulatorHost := os.Getenv("DATASTORE_EMULATOR_HOST"); emulatorHost != "" {
		log.Println("Using Datastore emulator at " + emulatorHost)
	}
	tokenVerifier, err := auth.NewFirebaseTokenVerifier(ctx, os.Getenv("PROJECT_ID"))
	if err != nil {
		log.Fatal("Failed to initialize Firebase Auth token verifier: " + err.Error())
	}

	dbConnector, initError := firestore.New("(default)")
	if initError != nil {
		log.Fatal("Failed to initialize Firestore DB connector: " + initError.Error())
	}
	eventConnector := &firestore.EventConnector{Db: dbConnector, CollectionName: os.Getenv("EVENTS_COLLECTION")}
	sheetConnector := &firestore.SheetConnector{Db: dbConnector, CollectionName: os.Getenv("DB")}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	if err := http.ListenAndServe(":"+port, router.NewRouter(sheetConnector, eventConnector, tokenVerifier)); err != nil {
		log.Fatal(err)
	}
}
