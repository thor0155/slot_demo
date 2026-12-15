package catalog

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func encode(t *testing.T, w, h int, enc func(*bytes.Buffer, image.Image) error) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, enc(&b, image.NewRGBA(image.Rect(0, 0, w, h))))
	return b.Bytes()
}

func pngEnc(b *bytes.Buffer, m image.Image) error  { return png.Encode(b, m) }
func jpegEnc(b *bytes.Buffer, m image.Image) error { return jpeg.Encode(b, m, nil) }
func gifEnc(b *bytes.Buffer, m image.Image) error  { return gif.Encode(b, m, nil) }

// noisy is a PNG too random to compress below MaxIconBytes.
func noisy(t *testing.T, side int) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, side, side))
	rand.New(rand.NewSource(1)).Read(m.Pix)
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, m))
	return b.Bytes()
}

func TestCheckIcon(t *testing.T) {
	cases := map[string]struct {
		data []byte
		want string // content type; empty: refused
	}{
		"png 512":          {encode(t, 512, 512, pngEnc), "image/png"},
		"jpeg 256":         {encode(t, 256, 256, jpegEnc), "image/jpeg"},
		"png 1024":         {encode(t, 1024, 1024, pngEnc), "image/png"},
		"not square":       {encode(t, 512, 256, pngEnc), ""},
		"too small":        {encode(t, 128, 128, pngEnc), ""},
		"too large a side": {encode(t, 2048, 2048, pngEnc), ""},
		"too many bytes":   {noisy(t, 512), ""},
		"gif":              {encode(t, 256, 256, gifEnc), ""},
		"svg":              {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), ""},
		"empty":            {nil, ""},
		"truncated png":    {encode(t, 512, 512, pngEnc)[:20], ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := CheckIcon(c.data)
			assert.Equal(t, c.want, got)
			if c.want == "" {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
