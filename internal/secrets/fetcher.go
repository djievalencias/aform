// Package secrets consolidates AWS Secrets Manager retrieval. Prior to this
// package, cache, queue, and database each carried a near-identical
// fetchSecretURL helper.
package secrets

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// Fetcher resolves a named secret to its string value.
type Fetcher interface {
	Fetch(ctx context.Context, secretName string) (string, error)
}

// secretsManagerAPI captures the single method we need from the AWS client.
// Declared here so tests can stub the AWS call without dialing.
type secretsManagerAPI interface {
	GetSecretValue(ctx context.Context, params *secretsmanager.GetSecretValueInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
}

// awsFetcher implements Fetcher against AWS Secrets Manager.
type awsFetcher struct {
	// newClient lets tests inject a fake secretsmanager client.
	newClient func(ctx context.Context, region string, source string) (secretsManagerAPI, error)
}

// Default is the package-level Fetcher used by Fetch(). Swap it in tests.
var Default Fetcher = &awsFetcher{newClient: defaultNewClient}

// Fetch is a convenience for callers that just want the string value.
// It uses a 15-second timeout and Default fetcher.
func Fetch(secretName string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return Default.Fetch(ctx, secretName)
}

func (f *awsFetcher) Fetch(ctx context.Context, secretName string) (string, error) {
	secretRegion := os.Getenv("AWS_SECRET_REGION")
	secretSource := os.Getenv("AWS_SECRET_SOURCE")
	if secretSource == "" {
		secretSource = "FROM_ENV"
	}
	if secretRegion == "" {
		return "", fmt.Errorf("AWS_SECRET_REGION is required when using secret manager")
	}

	client, err := f.newClient(ctx, secretRegion, secretSource)
	if err != nil {
		return "", err
	}

	result, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(secretName),
	})
	if err != nil {
		return "", fmt.Errorf("failed to retrieve secret %q: %w", secretName, err)
	}
	if result.SecretString == nil {
		return "", fmt.Errorf("secret %q has no string value", secretName)
	}
	return *result.SecretString, nil
}

func defaultNewClient(ctx context.Context, region, source string) (secretsManagerAPI, error) {
	var cfg aws.Config
	var err error
	switch source {
	case "DEFAULT_SERVER":
		cfg, err = awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
	default:
		accessKey := os.Getenv("S3_ACCESS_KEY")
		secretKey := os.Getenv("S3_SECRET_KEY")
		if accessKey == "" || secretKey == "" {
			return nil, fmt.Errorf("S3_ACCESS_KEY and S3_SECRET_KEY are required when AWS_SECRET_SOURCE=FROM_ENV")
		}
		cfg, err = awsconfig.LoadDefaultConfig(ctx,
			awsconfig.WithRegion(region),
			awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
		)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}
	return secretsmanager.NewFromConfig(cfg), nil
}
