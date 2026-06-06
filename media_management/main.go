package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"media_management/adapter"
	"media_management/db"
	"media_management/repository"
	"media_management/restapi"
	"media_management/service"
	"media_management/util"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
)

func main() {
	log.Println("Starting Media Management Service with Repositories...")

	// 1. Load config
	cfg, err := util.LoadConfig()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	// 2. Initialize Database and run migrations
	database, err := db.InitDB(cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBSSLMode)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer database.Close()

	// 3. Setup Repositories and Adapters
	mediaDocsRepo := repository.NewMediaDocsRepo(database)
	mediaLib := adapter.NewMediaLibrary(mediaDocsRepo)
	textExtractor := adapter.NewTextExtractor(cfg.TextExtractorURL)

	// 4. Setup Service
	svc := service.NewMediaManagementService(mediaLib, textExtractor, cfg)

	// 5. Setup Handler
	h := restapi.NewHandler(svc)

	// 6. Setup Fiber Application
	app := fiber.New(fiber.Config{
		AppName: "Media Management Service",
	})

	// Add middlewares
	app.Use(logger.New())
	app.Use(recover.New())

	// Register Routes
	restapi.RegisterRoutes(app, h)

	// 7. Start server with graceful shutdown
	go func() {
		addr := ":" + cfg.Port
		log.Printf("Server listening on %s", addr)
		if err := app.Listen(addr); err != nil {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	// Wait for termination signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")
	_, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := app.Shutdown(); err != nil {
		log.Printf("Error during server shutdown: %v", err)
	}

	log.Println("Server gracefully stopped.")
}
