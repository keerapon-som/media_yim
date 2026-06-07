.PHONY: help dev-frontend dev-backend build-app clean install-deps download-model

# Default target: shows help menu
help:
	@echo "======================================================================"
	@echo "                   Media Yim (มีรอยยิ้ม) - Build Commands              "
	@echo "======================================================================"
	@echo "Available commands:"
	@echo "  make dev-frontend   - Start Electron + React development shell (spawns Go sidecar)"
	@echo "  make dev-backend    - Start Go Sidecar backend server individually on port 8080"
	@echo "  make build-app      - Build and package the production desktop application"
	@echo "  make install-deps   - Install Go module dependencies and frontend npm packages"
	@echo "  make download-model - Download the whisper.cpp base model (ggml-base.bin)"
	@echo "  make clean          - Delete compiled binaries, dist folders, and release packages"
	@echo "======================================================================"

# 1. Download AI Models
download-model:
	@echo "Downloading whisper.cpp base model (ggml-base.bin)..."
	@if not exist "assets\models" mkdir "assets\models"
	@curl -L -o assets/models/ggml-base.bin https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin

# 2. Start Electron + React Desktop Application (Development Mode)
dev-frontend:
	@echo "Starting React development server and Electron..."
	cd frontend && npm run start

# 2. Start Go Sidecar backend server individually (e.g. for endpoint testing on port 8080)
dev-backend:
	@echo "Building and starting Go sidecar server on port 8080..."
	go run -tags sqlite_extensions main.go -port 8080

# 3. Build and package the desktop application installer (.dmg, .app, .exe, etc.)
build-app:
	@echo "Compiling backend and packaging production desktop application..."
	cd frontend && npm run dist

# Install all workspace dependencies
install-deps:
	@echo "Installing Go dependencies..."
	go mod tidy
	@echo "Installing frontend npm packages..."
	cd frontend && npm install

# Clean up build artifacts
clean:
	@echo "Cleaning compiled sidecar and release bundles..."
	rm -f media_yim_sidecar
	rm -rf frontend/dist
	rm -rf frontend/release
	@echo "Clean completed."
