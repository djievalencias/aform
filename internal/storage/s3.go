package storage

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3Client is the process-wide object store. Production sets it to *S3Storage
// via InitS3(). Tests can swap it for a fake satisfying ObjectStore.
var S3Client ObjectStore

// s3PutAPI captures the single method we use on *s3.Client so tests can substitute it.
type s3PutAPI interface {
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}

// s3PresignAPI captures the single method we use on *s3.PresignClient.
type s3PresignAPI interface {
	PresignGetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.PresignOptions)) (*v4.PresignedHTTPRequest, error)
}

type S3Storage struct {
	client        s3PutAPI
	presignClient s3PresignAPI
	bucket        string
	region        string
	publicAsset   bool
}

func InitS3() {
	bucket := os.Getenv("S3_BUCKET")
	region := os.Getenv("S3_REGION")
	endpoint := os.Getenv("S3_ENDPOINT")
	secretSource := os.Getenv("AWS_SECRET_SOURCE")
	if secretSource == "" {
		secretSource = "FROM_ENV"
	}
	publicAsset := strings.EqualFold(os.Getenv("AWS_PUBLIC_ASSET"), "true")

	if bucket == "" || region == "" {
		log.Println("[WARN] S3 configuration not set (S3_BUCKET/S3_REGION missing), file upload will be disabled")
		return
	}

	var cfg aws.Config
	var err error

	switch secretSource {
	case "DEFAULT_SERVER":
		cfg, err = config.LoadDefaultConfig(context.Background(),
			config.WithRegion(region),
		)
		if err != nil {
			log.Fatalf("Failed to load AWS default config: %v", err)
		}
		log.Println("[INFO] Using DEFAULT_SERVER (IAM Role) for S3 credentials")

	default: // "FROM_ENV"
		accessKey := os.Getenv("S3_ACCESS_KEY")
		secretKey := os.Getenv("S3_SECRET_KEY")
		if accessKey == "" || secretKey == "" {
			log.Println("[WARN] S3 credentials not set (S3_ACCESS_KEY/S3_SECRET_KEY missing), file upload will be disabled")
			return
		}
		creds := credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")
		cfg, err = config.LoadDefaultConfig(context.Background(),
			config.WithRegion(region),
			config.WithCredentialsProvider(creds),
		)
		if err != nil {
			log.Fatalf("Failed to load AWS config with static credentials: %v", err)
		}
		log.Println("[INFO] Using FROM_ENV (static credentials) for S3 credentials")
	}

	var client *s3.Client
	if endpoint != "" {
		client = s3.NewFromConfig(cfg, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(endpoint)
			o.UsePathStyle = true
		})
	} else {
		client = s3.NewFromConfig(cfg)
	}

	S3Client = &S3Storage{
		client:        client,
		presignClient: s3.NewPresignClient(client),
		bucket:        bucket,
		region:        region,
		publicAsset:   publicAsset,
	}

	log.Printf("[INFO] S3 storage initialized bucket=%s region=%s secret_source=%s public_asset=%v", bucket, region, secretSource, publicAsset)
}

// Upload uploads data to S3 and returns the public URL (if public) or the S3 object key (if private).
func (s *S3Storage) Upload(data []byte, key string, contentType string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	input := &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
	}

	if _, err := s.client.PutObject(ctx, input); err != nil {
		return "", fmt.Errorf("failed to upload to S3: %w", err)
	}

	if s.publicAsset {
		return s.buildPublicURL(key), nil
	}

	return key, nil
}

// PresignURL generates a pre-signed GET URL for the given S3 object key.
func (s *S3Storage) PresignURL(key string, expiry time.Duration) (string, error) {
	req, err := s.presignClient.PresignGetObject(context.Background(), &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(expiry))
	if err != nil {
		return "", fmt.Errorf("failed to presign URL: %w", err)
	}
	return req.URL, nil
}

// IsPublic returns whether the storage is configured for public assets.
func (s *S3Storage) IsPublic() bool {
	return s.publicAsset
}

func (s *S3Storage) buildPublicURL(key string) string {
	endpoint := os.Getenv("S3_ENDPOINT")
	if endpoint != "" {
		return fmt.Sprintf("%s/%s/%s", endpoint, s.bucket, key)
	}
	return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", s.bucket, s.region, key)
}
