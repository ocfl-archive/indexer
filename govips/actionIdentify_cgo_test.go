//go:build cgo && govips

package govips

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func createTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestActionIdentifyGoVips_Stream(t *testing.T) {
	data := createTestPNG(t, 12, 8)
	ad := NewActionDispatcher(nil)
	action := NewActionIdentifyGoVips(NameIdentify, "", "", false, 10*time.Second, false, ad)
	require.NotNil(t, action)

	res, err := action.Stream(context.Background(), "image/png", bytes.NewReader(data), "test.png")
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Equal(t, uint(12), res.Width)
	require.Equal(t, uint(8), res.Height)
	require.Equal(t, "image", res.Type)
	require.Equal(t, "PNG", res.Subtype)
	require.Contains(t, res.Mimetypes, "image/png")

	meta, ok := res.Metadata[NameIdentify].(IdentifyMetadata)
	require.True(t, ok)
	require.Equal(t, "govips", meta.Engine)
	require.Equal(t, "test.png", meta.Name)
	require.Equal(t, 12, meta.Width)
	require.Equal(t, 8, meta.Height)
	require.Equal(t, "PNG", meta.Format)
}

func TestActionIdentifyGoVips_DoV2(t *testing.T) {
	data := createTestPNG(t, 16, 10)
	path := filepath.Join(t.TempDir(), "test.png")
	require.NoError(t, os.WriteFile(path, data, 0644))

	ad := NewActionDispatcher(nil)
	action := NewActionIdentifyGoVips(NameIdentify, "", "", false, 10*time.Second, false, ad)
	require.NotNil(t, action)

	res, err := action.DoV2(context.Background(), path)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Equal(t, uint(16), res.Width)
	require.Equal(t, uint(10), res.Height)
	require.Contains(t, res.Mimetypes, "image/png")

	meta, ok := res.Metadata[NameIdentify].(IdentifyMetadata)
	require.True(t, ok)
	require.Equal(t, path, meta.Name)
	require.Equal(t, 16, meta.Width)
	require.Equal(t, 10, meta.Height)
}
