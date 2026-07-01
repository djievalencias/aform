package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeS3 struct {
	putErr error
	gotIn  *s3.PutObjectInput
}

func (f *fakeS3) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	f.gotIn = in
	if f.putErr != nil {
		return nil, f.putErr
	}
	return &s3.PutObjectOutput{}, nil
}

type fakePresign struct {
	out *v4.PresignedHTTPRequest
	err error
}

func (f *fakePresign) PresignGetObject(_ context.Context, _ *s3.GetObjectInput, _ ...func(*s3.PresignOptions)) (*v4.PresignedHTTPRequest, error) {
	return f.out, f.err
}

func newS3Fixture(public bool) (*S3Storage, *fakeS3, *fakePresign) {
	put := &fakeS3{}
	pre := &fakePresign{}
	return &S3Storage{
		client:        put,
		presignClient: pre,
		bucket:        "test-bucket",
		region:        "ap-southeast-3",
		publicAsset:   public,
	}, put, pre
}

func TestS3Storage_Upload_Private_ReturnsKey(t *testing.T) {
	store, put, _ := newS3Fixture(false)

	url, err := store.Upload([]byte("payload"), "uploads/foo.png", "image/png")
	require.NoError(t, err)
	assert.Equal(t, "uploads/foo.png", url)

	require.NotNil(t, put.gotIn)
	assert.Equal(t, "test-bucket", *put.gotIn.Bucket)
	assert.Equal(t, "uploads/foo.png", *put.gotIn.Key)
	assert.Equal(t, "image/png", *put.gotIn.ContentType)
}

func TestS3Storage_Upload_Public_NoEndpoint_ReturnsAmazonURL(t *testing.T) {
	t.Setenv("S3_ENDPOINT", "")
	store, _, _ := newS3Fixture(true)

	url, err := store.Upload([]byte("payload"), "uploads/foo.png", "image/png")
	require.NoError(t, err)
	assert.Equal(t, "https://test-bucket.s3.ap-southeast-3.amazonaws.com/uploads/foo.png", url)
}

func TestS3Storage_Upload_Public_WithEndpoint_UsesPathStyle(t *testing.T) {
	t.Setenv("S3_ENDPOINT", "https://s3.idcloud.example.com")
	store, _, _ := newS3Fixture(true)

	url, err := store.Upload([]byte("payload"), "uploads/foo.png", "image/png")
	require.NoError(t, err)
	assert.Equal(t, "https://s3.idcloud.example.com/test-bucket/uploads/foo.png", url)
}

func TestS3Storage_Upload_PutObjectError_Propagates(t *testing.T) {
	store, put, _ := newS3Fixture(false)
	put.putErr = errors.New("403 access denied")

	_, err := store.Upload([]byte("payload"), "key", "ct")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "upload to S3")
}

func TestS3Storage_PresignURL_Success(t *testing.T) {
	store, _, pre := newS3Fixture(false)
	pre.out = &v4.PresignedHTTPRequest{URL: "https://example.com/signed?sig=xyz"}

	url, err := store.PresignURL("uploads/foo.png", 15*time.Minute)
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/signed?sig=xyz", url)
}

func TestS3Storage_PresignURL_Error_Propagates(t *testing.T) {
	store, _, pre := newS3Fixture(false)
	pre.err = errors.New("signer failure")

	_, err := store.PresignURL("k", time.Minute)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "presign URL")
}

func TestS3Storage_IsPublic(t *testing.T) {
	pub, _, _ := newS3Fixture(true)
	priv, _, _ := newS3Fixture(false)

	assert.True(t, pub.IsPublic())
	assert.False(t, priv.IsPublic())
}

func TestS3Storage_BuildPublicURL_NoEndpoint(t *testing.T) {
	t.Setenv("S3_ENDPOINT", "")
	store, _, _ := newS3Fixture(true)
	assert.Equal(t,
		"https://test-bucket.s3.ap-southeast-3.amazonaws.com/foo/bar.png",
		store.buildPublicURL("foo/bar.png"),
	)
}

func TestS3Storage_BuildPublicURL_WithEndpoint(t *testing.T) {
	t.Setenv("S3_ENDPOINT", "https://endpoint.example")
	store, _, _ := newS3Fixture(true)
	assert.Equal(t,
		"https://endpoint.example/test-bucket/foo/bar.png",
		store.buildPublicURL("foo/bar.png"),
	)
}

// Compile-time guard that *S3Storage satisfies ObjectStore.
var _ ObjectStore = (*S3Storage)(nil)
