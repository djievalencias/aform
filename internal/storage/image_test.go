package storage

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsImageContentType(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"image/jpeg", true},
		{"image/png", true},
		{"image/gif", true},
		{"image/webp", true},
		{"image/svg+xml", false},
		{"application/pdf", false},
		{"text/plain", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.want, IsImageContentType(tt.in))
		})
	}
}

func TestCompressImage_SmallImage_ReturnedUnchanged(t *testing.T) {
	img := makePNG(t, 10, 10, color.RGBA{255, 0, 0, 255})
	data, ct, err := CompressImage(bytes.NewReader(img), "image/png")
	require.NoError(t, err)
	assert.Equal(t, "image/png", ct, "small image should keep original content type")
	assert.Equal(t, img, data, "small image should be returned byte-for-byte")
}

func TestCompressImage_ReaderError(t *testing.T) {
	_, _, err := CompressImage(&errReader{}, "image/png")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read image")
}

func TestCompressImage_NonImageData_FailsDecode(t *testing.T) {
	// Build a payload larger than MaxImageSize so CompressImage attempts to decode it.
	junk := bytes.Repeat([]byte("x"), MaxImageSize+1)
	_, _, err := CompressImage(bytes.NewReader(junk), "image/jpeg")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "decode")
}

func TestCompressImage_LargeJPEG_CompressedUnderLimit(t *testing.T) {
	// Make a JPEG that's roughly above MaxImageSize using high-entropy noise that
	// jpeg doesn't compress well.
	big := makeNoisyJPEG(t, 3000, 3000)
	require.Greater(t, len(big), MaxImageSize, "test setup must produce an image >2MB")

	data, ct, err := CompressImage(bytes.NewReader(big), "image/jpeg")
	require.NoError(t, err)
	assert.LessOrEqual(t, len(data), MaxImageSize)
	assert.Equal(t, "image/jpeg", ct)

	// Verify the result is still a valid decodable JPEG.
	_, err = jpeg.Decode(bytes.NewReader(data))
	assert.NoError(t, err)
}

// --- helpers ---

func makePNG(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func makeNoisyJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	// Pseudo-random pattern that JPEG can't squeeze well.
	var seed uint32 = 0x12345678
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			seed = seed*1103515245 + 12345
			r := uint8(seed >> 16)
			g := uint8(seed >> 8)
			b := uint8(seed)
			img.Set(x, y, color.RGBA{r, g, b, 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, &jpeg.Options{Quality: 100}))
	return buf.Bytes()
}

type errReader struct{}

func (errReader) Read(_ []byte) (int, error) {
	return 0, &readErr{}
}

type readErr struct{}

func (*readErr) Error() string { return strings.Repeat("e", 1) }
