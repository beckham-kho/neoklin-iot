package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddr       string
	DatabaseURL    string
	MQTTURL        string
	MQTTClientID   string
	MQTTUsername   string
	MQTTPassword   string
	OfflineAfter   time.Duration
	APIKey         string
	DevEndpoints   bool
	CommandTTL     time.Duration
	ConfirmTimeout time.Duration
}

func Load() Config {
	return Config{
		HTTPAddr:       env("HTTP_ADDR", ":8080"),
		DatabaseURL:    env("DATABASE_URL", "postgres://laundry:laundry@localhost:5433/laundry?sslmode=disable"),
		MQTTURL:        env("MQTT_URL", "tcp://localhost:1883"),
		MQTTClientID:   env("MQTT_CLIENT_ID", "laundry-backend"),
		MQTTUsername:   env("MQTT_USERNAME", ""),
		MQTTPassword:   env("MQTT_PASSWORD", ""),
		OfflineAfter:   envDuration("OFFLINE_AFTER", 20*time.Second),
		APIKey:         env("API_KEY", "dev-key"),
		DevEndpoints:   envBool("DEV_ENDPOINTS", true),
		CommandTTL:     envDuration("COMMAND_TTL", 60*time.Second),
		ConfirmTimeout: envDuration("CONFIRM_TIMEOUT", 15*time.Second),
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func envBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
