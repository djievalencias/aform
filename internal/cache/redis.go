package cache

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/devops-institute/aform/internal/secrets"
	"github.com/redis/go-redis/v9"
)

type RedisStore struct {
	client *redis.Client
}

type cacheSecret struct {
	Addr     string `json:"addr"`
	User     string `json:"user"`
	Password string `json:"password"`
}

func NewRedisStore(redisURL string) (*RedisStore, error) {
	if secretName := os.Getenv("CACHE_SECRET_NAME"); secretName != "" {
		secret, err := secrets.Fetch(secretName)
		if err != nil {
			return nil, fmt.Errorf("failed to load cache secret: %w", err)
		}
		log.Printf("[INFO] Loaded cache config from AWS Secrets Manager (secret=%s)", secretName)
		var s cacheSecret
		if err := json.Unmarshal([]byte(secret), &s); err != nil {
			return nil, fmt.Errorf("failed to deserialize the secret cache: %w", err)
		}
		password := ""
		if s.Password != "" {
			password = ":" + s.Password + "@"
		}
		user := ""
		if s.User != "" {
			user = s.User
		}
		redisURL = fmt.Sprintf("rediss://%s%s%s/0", user, password, s.Addr)
	}

	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse redis URL: %w", err)
	}


	opts.TLSConfig = &tls.Config{
    	InsecureSkipVerify: true,
	}

	client := redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to redis: %w", err)
	}
	return &RedisStore{client: client}, nil
}

func (s *RedisStore) SetSession(ctx context.Context, sessionID string, data map[string]interface{}, ttl time.Duration) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, "session:"+sessionID, b, ttl).Err()
}

func (s *RedisStore) GetSession(ctx context.Context, sessionID string) (map[string]interface{}, error) {
	val, err := s.client.Get(ctx, "session:"+sessionID).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(val), &data); err != nil {
		return nil, err
	}
	return data, nil
}

func (s *RedisStore) DeleteSession(ctx context.Context, sessionID string) error {
	return s.client.Del(ctx, "session:"+sessionID).Err()
}

