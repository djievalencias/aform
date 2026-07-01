package database

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/devops-institute/aform/internal/secrets"
	_ "github.com/lib/pq"
)

type dbSecret struct {
	Host     string `json:"host"`
	Port     string `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	Database string `json:"database"`
}

func Connect(databaseURL string) (*sql.DB, error) {
	if secretName := os.Getenv("DB_SECRET_NAME"); secretName != "" {
		secret, err := secrets.Fetch(secretName)
		if err != nil {
			return nil, fmt.Errorf("failed to load DB secret: %w", err)
		}
		log.Printf("[INFO] Loaded DATABASE_URL from AWS Secrets Manager (secret=%s)", secretName)
		var s dbSecret
		if err := json.Unmarshal([]byte(secret), &s); err != nil {
			return nil, fmt.Errorf("failed to deserialize the secret DB: %w", err)
		}
		databaseURL = fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=require",
			s.Host, s.Port, s.Username, s.Password, s.Database)
	}

	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	return db, nil
}

func RunMigrations(db *sql.DB) error {
	migration, err := os.ReadFile("migrations/001_init.sql")
	if err != nil {
		return fmt.Errorf("failed to read migration file: %w", err)
	}
	_, err = db.Exec(string(migration))
	if err != nil {
		return fmt.Errorf("failed to run migration: %w", err)
	}
	return nil
}

