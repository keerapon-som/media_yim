package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"media_yim/internal/database"
	"media_yim/internal/server"
)

func main() {
	// 1. Parse command line arguments
	port := flag.String("port", "8080", "Port to run the Go backend server on")
	appData := flag.String("appdata", "", "Directory path to store database and temporary files")
	flag.Parse()

	// If appdata flag is not provided, use default local user config directory
	var resolvedAppData string
	if *appData != "" {
		resolvedAppData = *appData
	} else {
		userConfigDir, err := os.UserConfigDir()
		if err != nil {
			// Fallback to local directory
			userConfigDir = "."
		}
		resolvedAppData = filepath.Join(userConfigDir, "media_yim")
	}

	// 2. Initialize Database and (optionally) Load sqlite-vec extension
	err := database.InitDB(resolvedAppData)
	if err != nil {
		fmt.Printf("Fatal Error initializing database: %v\n", err)
		os.Exit(1)
	}
	defer database.CloseDB()

	// 3. Initialize HTTP Server and Routes
	srv := server.NewServer()
	handler := srv.SetupRoutes()

	// 4. Start Server
	serverAddr := fmt.Sprintf("127.0.0.1:%s", *port)
	fmt.Printf("Media Yim Go sidecar server started on http://%s\n", serverAddr)
	fmt.Printf("All logs will be handled by Electron\n")

	if err := http.ListenAndServe(serverAddr, handler); err != nil {
		fmt.Printf("Fatal Error starting HTTP server: %v\n", err)
		os.Exit(1)
	}
}
