package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoad_ReturnsDefaults_WhenEnvUnset(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("REDIS_URL", "")
	t.Setenv("RABBITMQ_URL", "")
	t.Setenv("SESSION_KEY", "")

	cfg := Load()

	assert.Equal(t, "8080", cfg.Port)
	assert.Contains(t, cfg.DatabaseURL, "postgres://")
	assert.Contains(t, cfg.RedisURL, "redis://")
	assert.Contains(t, cfg.RabbitMQURL, "amqp://")
	assert.NotEmpty(t, cfg.SessionKey)
}

func TestLoad_UsesEnvWhenSet(t *testing.T) {
	t.Setenv("PORT", "9000")
	t.Setenv("DATABASE_URL", "postgres://u:p@db:5432/x")
	t.Setenv("REDIS_URL", "redis://r:6379/1")
	t.Setenv("RABBITMQ_URL", "amqps://mq:5671/")
	t.Setenv("SESSION_KEY", "test-key")

	cfg := Load()

	assert.Equal(t, "9000", cfg.Port)
	assert.Equal(t, "postgres://u:p@db:5432/x", cfg.DatabaseURL)
	assert.Equal(t, "redis://r:6379/1", cfg.RedisURL)
	assert.Equal(t, "amqps://mq:5671/", cfg.RabbitMQURL)
	assert.Equal(t, "test-key", cfg.SessionKey)
}

func TestGetEnv_EmptyValueFallsBackToDefault(t *testing.T) {
	t.Setenv("AFORM_TEST_KEY", "")
	got := getEnv("AFORM_TEST_KEY", "fallback")
	assert.Equal(t, "fallback", got)
}

func TestGetEnv_UnsetKeyReturnsDefault(t *testing.T) {
	got := getEnv("AFORM_TEST_DEFINITELY_UNSET_KEY_xyz123", "default-value")
	assert.Equal(t, "default-value", got)
}

func TestGetEnv_NonEmptyValueWins(t *testing.T) {
	t.Setenv("AFORM_TEST_KEY", "actual")
	got := getEnv("AFORM_TEST_KEY", "fallback")
	assert.Equal(t, "actual", got)
}
