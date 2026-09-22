package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"

	"seatreservation/internal/app"
	"seatreservation/internal/config"
	"seatreservation/internal/database"
)

func main() {
	config.LoadConfig()

	if err := database.Connect(); err != nil {
		log.Fatalln("[db] error connecting to database:", err)
	}
	if err := database.Seed(); err != nil {
		log.Fatalln("[db] error seeding database:", err)
	}

	application := app.NewApp()

	go func() {
		if err := application.Start(); err != nil {
			log.Fatalln("[http] error starting server:", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	log.Println("[main] shutting down...")
	if err := application.Shutdown(); err != nil {
		log.Printf("[main] error during shutdown: %v", err)
	}
}