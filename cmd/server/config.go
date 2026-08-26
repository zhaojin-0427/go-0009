package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"time"
)

type config struct {
	Address        string
	DatabasePath   string
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	ReviewKey      ed25519.PublicKey
	DispositionKey ed25519.PublicKey
}

func loadConfig() (config, error) {
	value := config{
		Address: envOr("HTTP_ADDRESS", ":8080"), DatabasePath: envOr("DATABASE_PATH", "cold-chain.db"),
		ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second,
	}
	if value.DatabasePath == "" {
		return config{}, fmt.Errorf("DATABASE_PATH must not be empty")
	}
	var err error
	if value.ReviewKey, err = publicKeyEnv("REVIEW_PUBLIC_KEY"); err != nil {
		return config{}, err
	}
	if value.DispositionKey, err = publicKeyEnv("DISPOSITION_PUBLIC_KEY"); err != nil {
		return config{}, err
	}
	return value, nil
}

func publicKeyEnv(name string) (ed25519.PublicKey, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return nil, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(decoded) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%s must be a base64 Ed25519 public key", name)
	}
	return ed25519.PublicKey(decoded), nil
}

func envOr(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
