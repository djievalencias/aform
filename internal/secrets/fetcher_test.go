package secrets

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubSM is a tiny fake implementing the secretsManagerAPI interface.
type stubSM struct {
	out *secretsmanager.GetSecretValueOutput
	err error

	gotID string
}

func (s *stubSM) GetSecretValue(_ context.Context, in *secretsmanager.GetSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	if in.SecretId != nil {
		s.gotID = *in.SecretId
	}
	return s.out, s.err
}

func TestFetch_MissingRegion_ReturnsError(t *testing.T) {
	t.Setenv("AWS_SECRET_REGION", "")
	_, err := Fetch("any")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "AWS_SECRET_REGION")
}

func TestFetch_FromEnv_MissingAccessKey_ReturnsError(t *testing.T) {
	t.Setenv("AWS_SECRET_REGION", "ap-southeast-3")
	t.Setenv("AWS_SECRET_SOURCE", "FROM_ENV")
	t.Setenv("S3_ACCESS_KEY", "")
	t.Setenv("S3_SECRET_KEY", "")

	_, err := Fetch("any")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "S3_ACCESS_KEY")
}

func TestAwsFetcher_Fetch_Success(t *testing.T) {
	t.Setenv("AWS_SECRET_REGION", "ap-southeast-3")
	t.Setenv("AWS_SECRET_SOURCE", "FROM_ENV")
	t.Setenv("S3_ACCESS_KEY", "ak")
	t.Setenv("S3_SECRET_KEY", "sk")

	sm := &stubSM{
		out: &secretsmanager.GetSecretValueOutput{SecretString: aws.String(`{"k":"v"}`)},
	}
	f := &awsFetcher{
		newClient: func(_ context.Context, region, source string) (secretsManagerAPI, error) {
			assert.Equal(t, "ap-southeast-3", region)
			assert.Equal(t, "FROM_ENV", source)
			return sm, nil
		},
	}

	got, err := f.Fetch(context.Background(), "my-secret")
	require.NoError(t, err)
	assert.Equal(t, `{"k":"v"}`, got)
	assert.Equal(t, "my-secret", sm.gotID)
}

func TestAwsFetcher_Fetch_DefaultsSourceToFromEnv(t *testing.T) {
	t.Setenv("AWS_SECRET_REGION", "ap-southeast-3")
	t.Setenv("AWS_SECRET_SOURCE", "") // empty → defaults to FROM_ENV
	t.Setenv("S3_ACCESS_KEY", "ak")
	t.Setenv("S3_SECRET_KEY", "sk")

	var observedSource string
	f := &awsFetcher{
		newClient: func(_ context.Context, _, source string) (secretsManagerAPI, error) {
			observedSource = source
			return &stubSM{out: &secretsmanager.GetSecretValueOutput{SecretString: aws.String("ok")}}, nil
		},
	}
	_, err := f.Fetch(context.Background(), "x")
	require.NoError(t, err)
	assert.Equal(t, "FROM_ENV", observedSource)
}

func TestAwsFetcher_Fetch_DefaultServerSource_DoesntRequireKeys(t *testing.T) {
	t.Setenv("AWS_SECRET_REGION", "ap-southeast-3")
	t.Setenv("AWS_SECRET_SOURCE", "DEFAULT_SERVER")
	t.Setenv("S3_ACCESS_KEY", "") // intentionally unset
	t.Setenv("S3_SECRET_KEY", "")

	var observedSource string
	f := &awsFetcher{
		newClient: func(_ context.Context, _, source string) (secretsManagerAPI, error) {
			observedSource = source
			return &stubSM{out: &secretsmanager.GetSecretValueOutput{SecretString: aws.String("ok")}}, nil
		},
	}
	_, err := f.Fetch(context.Background(), "x")
	require.NoError(t, err)
	assert.Equal(t, "DEFAULT_SERVER", observedSource)
}

func TestAwsFetcher_Fetch_ClientFactoryError_Propagated(t *testing.T) {
	t.Setenv("AWS_SECRET_REGION", "ap-southeast-3")
	t.Setenv("AWS_SECRET_SOURCE", "DEFAULT_SERVER")

	f := &awsFetcher{
		newClient: func(_ context.Context, _, _ string) (secretsManagerAPI, error) {
			return nil, errors.New("aws config boom")
		},
	}
	_, err := f.Fetch(context.Background(), "x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "aws config boom")
}

func TestAwsFetcher_Fetch_GetSecretValueError_Propagated(t *testing.T) {
	t.Setenv("AWS_SECRET_REGION", "ap-southeast-3")
	t.Setenv("AWS_SECRET_SOURCE", "DEFAULT_SERVER")

	f := &awsFetcher{
		newClient: func(_ context.Context, _, _ string) (secretsManagerAPI, error) {
			return &stubSM{err: errors.New("access denied")}, nil
		},
	}
	_, err := f.Fetch(context.Background(), "x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "retrieve secret")
}

func TestAwsFetcher_Fetch_NilSecretString_ReturnsError(t *testing.T) {
	t.Setenv("AWS_SECRET_REGION", "ap-southeast-3")
	t.Setenv("AWS_SECRET_SOURCE", "DEFAULT_SERVER")

	f := &awsFetcher{
		newClient: func(_ context.Context, _, _ string) (secretsManagerAPI, error) {
			return &stubSM{out: &secretsmanager.GetSecretValueOutput{SecretString: nil}}, nil
		},
	}
	_, err := f.Fetch(context.Background(), "x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no string value")
}

func TestFetch_UsesPackageDefault(t *testing.T) {
	// Restore Default after the test.
	original := Default
	defer func() { Default = original }()

	Default = &stubFetcher{value: "from-default"}
	got, err := Fetch("any")
	require.NoError(t, err)
	assert.Equal(t, "from-default", got)
}

type stubFetcher struct {
	value string
	err   error
}

func (s *stubFetcher) Fetch(_ context.Context, _ string) (string, error) {
	return s.value, s.err
}
