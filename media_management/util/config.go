package util

import (
	"log"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

type Config struct {
	Port             string `env:"PORT" envDefault:"8080"`
	DBHost           string `env:"DB_HOST" envDefault:"localhost"`
	DBPort           string `env:"DB_PORT" envDefault:"5432"`
	DBUser           string `env:"DB_USER" envDefault:"postgres"`
	DBPassword       string `env:"DB_PASSWORD" envDefault:"postgres"`
	DBName           string `env:"DB_NAME" envDefault:"media_management"`
	DBSSLMode        string `env:"DB_SSLMODE" envDefault:"disable"`
	TextExtractorURL string `env:"TEXT_EXTRACTOR_URL" envDefault:"http://localhost:8000"`
	CallbackBaseURL  string `env:"CALLBACK_BASE_URL" envDefault:"http://localhost:8080"`
}

func LoadConfig() (*Config, error) {
	// Load .env file if it exists, ignore errors since env variables can be set externally (like in Docker)
	_ = godotenv.Load()

	var cfg Config
	if err := env.Parse(&cfg); err != nil {
		log.Printf("Error parsing environment variables: %v", err)
		return nil, err
	}

	return &cfg, nil
}
