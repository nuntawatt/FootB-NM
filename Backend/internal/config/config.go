
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port               string
	DatabaseURL        string
	APIFootballKey     string
	APIFootballBaseURL string
	Season             int
	JWTSecret          string
	RedisURL           string
	MinioEndpoint      string
	MinioAccessKey     string
	MinioSecretKey     string
	MinioUseSSL        bool
	MinioBucket        string
	MinioPublicURL     string
}

func Load() (*Config, error) {
	if err := loadEnv(); err != nil {
		return nil, err
	}

	season, err := getInt("FOOTBALL_SEASON", 0)
	if err != nil {
		return nil, err
	}

	useSSL, err := getBool("MINIO_USE_SSL", false)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Port:               getString("PORT", "3000"),
		DatabaseURL:        getString("DATABASE_URL", ""),
		APIFootballKey:     getString("FOOTBALL_API_KEY", ""),
		APIFootballBaseURL: getString("FOOTBALL_API_BASE_URL", "https://v3.football.api-sports.io"),
		Season:             season,
		JWTSecret:          getString("JWT_SECRET", ""),
		RedisURL:           getString("REDIS_URL", "localhost:6379"),
		MinioEndpoint:      getString("MINIO_ENDPOINT", "localhost:9000"),
		MinioAccessKey:     getString("MINIO_ACCESS_KEY", ""),
		MinioSecretKey:     getString("MINIO_SECRET_KEY", ""),
		MinioUseSSL:        useSSL,
		MinioBucket:        getString("MINIO_BUCKET", ""),
		MinioPublicURL:     getString("MINIO_PUBLIC_URL", ""),
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func loadEnv() error {
	err := godotenv.Load()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load environment: %w", err)
	}

	return nil
}

func (c *Config) Validate() error {
	var missing []string

	required := map[string]string{
		"DATABASE_URL":     c.DatabaseURL,
		"JWT_SECRET":       c.JWTSecret,
		"MINIO_ACCESS_KEY": c.MinioAccessKey,
		"MINIO_SECRET_KEY": c.MinioSecretKey,
		"MINIO_BUCKET":     c.MinioBucket,
		"MINIO_PUBLIC_URL": c.MinioPublicURL,
	}

	for key, value := range required {
		if strings.TrimSpace(value) == "" {
			missing = append(missing, key)
		}
	}

	if len(missing) > 0 {
		return fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	if len(c.JWTSecret) < 32 {
		return errors.New("JWT_SECRET must be at least 32 characters")
	}

	if c.Season < 0 {
		return errors.New("FOOTBALL_SEASON cannot be negative")
	}

	if c.Port == "" {
		return errors.New("PORT is required")
	}

	return nil
}

func getString(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	return value
}

func getInt(key string, fallback int) (int, error) {
	value := os.Getenv(key)
	if strings.TrimSpace(value) == "" {
		return fallback, nil
	}

	number, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer, got %q: %w", key, value, err)
	}

	return number, nil
}

func getBool(key string, fallback bool) (bool, error) {
	value := os.Getenv(key)
	if strings.TrimSpace(value) == "" {
		return fallback, nil
	}

	result, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean, got %q: %w", key, value, err)
	}

	return result, nil
}
