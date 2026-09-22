package config

import (
	"log"
	"os"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	HTTPServerPort  string
	DatabaseURL     string
	ReservationTTL  time.Duration
	ExpiryInterval  time.Duration
}

var ConfigVars *Config

func LoadConfig() {
	if err := godotenv.Load(); err != nil {
		log.Println("[config] no .env file found, using environment variables")
	}

	ConfigVars = &Config{
		HTTPServerPort: getEnv("HTTP_SERVER_PORT", "3000"),
		DatabaseURL:    getEnv("DATABASE_URL", "data/seats.db"),
		ReservationTTL: getEnvDuration("RESERVATION_TTL", 10*time.Minute),
		ExpiryInterval: getEnvDuration("EXPIRY_INTERVAL", 15*time.Second),
	}
}

func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	value, exists := os.LookupEnv(key)
	if !exists {
		return defaultValue
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return defaultValue
	}
	return d
}