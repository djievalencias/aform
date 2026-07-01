package storage

import "time"

// ObjectStore is the contract consumers depend on for file storage.
// *S3Storage satisfies it.
type ObjectStore interface {
	Upload(data []byte, key string, contentType string) (string, error)
	PresignURL(key string, expiry time.Duration) (string, error)
	IsPublic() bool
}
