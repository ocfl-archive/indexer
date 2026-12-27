package indexer

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type stubIdentifyAction struct {
	name string
}

func (s *stubIdentifyAction) CanHandle(string, string) bool { return true }
func (s *stubIdentifyAction) GetWeight() uint               { return 50 }
func (s *stubIdentifyAction) GetCaps() ActionCapability     { return ACTFILEHEAD | ACTSTREAM }
func (s *stubIdentifyAction) GetName() string               { return s.name }
func (s *stubIdentifyAction) DoV2(context.Context, string) (*ResultV2, error) {
	return NewResultV2(), nil
}
func (s *stubIdentifyAction) Stream(context.Context, string, io.Reader, string) (*ResultV2, error) {
	return NewResultV2(), nil
}

func TestNewActionIdentifyV2_FallbackAndProvider(t *testing.T) {
	imageMagickProviderMu.Lock()
	orig := imageMagickProvider
	imageMagickProvider = nil
	imageMagickProviderMu.Unlock()
	t.Cleanup(func() {
		imageMagickProviderMu.Lock()
		imageMagickProvider = orig
		imageMagickProviderMu.Unlock()
	})

	ad := NewActionDispatcher(nil)
	cliAction := NewActionIdentifyV2(NameIdentify, "identify", "convert", false, 10*time.Second, false, ad)
	require.IsType(t, &ActionIdentifyV2{}, cliAction)

	err := RegisterImageMagickActionProvider(ImageMagickActionProvider{})
	require.Error(t, err)

	err = RegisterImageMagickActionProvider(ImageMagickActionProvider{
		New: func(name, _, _ string, _ bool, _ time.Duration, _ bool, ad *ActionDispatcher) Action {
			a := &stubIdentifyAction{name: name}
			ad.RegisterAction(a)
			return a
		},
	})
	require.NoError(t, err)

	err = RegisterImageMagickActionProvider(ImageMagickActionProvider{
		New: func(name, _, _ string, _ bool, _ time.Duration, _ bool, _ *ActionDispatcher) Action {
			return &stubIdentifyAction{name: name}
		},
	})
	require.Error(t, err)

	ad2 := NewActionDispatcher(nil)
	providedAction := NewActionIdentifyV2(NameIdentify, "identify", "convert", false, 10*time.Second, false, ad2)
	require.IsType(t, &stubIdentifyAction{}, providedAction)
}

func TestParseMagickJSON(t *testing.T) {
	t.Run("single object with setType", func(t *testing.T) {
		raw := `{"version":"1.0","image":{"format":"PNG","mimeType":"image/png","geometry":{"width":100,"height":200,"x":0,"y":0}}}`
		res, err := ParseMagickJSON([]byte(raw), NameIdentify, "sample.png", true)
		require.NoError(t, err)
		require.Equal(t, uint(100), res.Width)
		require.Equal(t, uint(200), res.Height)
		require.Equal(t, "image", res.Type)
		require.Equal(t, "PNG", res.Subtype)
		require.Equal(t, []string{"image/png"}, res.Mimetypes)

		meta, ok := res.Metadata[NameIdentify].(IdentifyMetadata)
		require.True(t, ok)
		require.Equal(t, "imagemagick", meta.Engine)
		require.Equal(t, "sample.png", meta.Name)
		require.Equal(t, 100, meta.Width)
		require.Equal(t, 200, meta.Height)
		require.Equal(t, 1, meta.Pages)
		require.Len(t, meta.Frames, 1)
	})

	t.Run("multi-frame array without setType", func(t *testing.T) {
		raw := `[{"image":{"format":"GIF","mimeType":"image/gif","geometry":{"width":50,"height":60,"x":0,"y":0}}},{"image":{"format":"GIF","mimeType":"image/gif","geometry":{"width":80,"height":40,"x":10,"y":5}}}]`
		res, err := ParseMagickJSON([]byte(raw), NameIdentify, "anim.gif", false)
		require.NoError(t, err)
		require.Equal(t, uint(90), res.Width)
		require.Equal(t, uint(60), res.Height)
		require.Empty(t, res.Type)
		require.Empty(t, res.Subtype)
		require.Equal(t, []string{"image/gif"}, res.Mimetypes)

		meta, ok := res.Metadata[NameIdentify].(IdentifyMetadata)
		require.True(t, ok)
		require.Equal(t, 2, meta.Pages)
		require.Len(t, meta.Frames, 2)
	})

	t.Run("pdf overrides type to text", func(t *testing.T) {
		raw := `{"image":{"format":"PDF","mimeType":"application/pdf","geometry":{"width":595,"height":842,"x":0,"y":0}}}`
		res, err := ParseMagickJSON([]byte(raw), NameIdentify, "doc.pdf", true)
		require.NoError(t, err)
		require.Equal(t, "text", res.Type)
		require.Equal(t, "PDF", res.Subtype)
	})

	t.Run("empty input returns error", func(t *testing.T) {
		_, err := ParseMagickJSON([]byte("   "), NameIdentify, "empty.png", true)
		require.Error(t, err)
	})
}

func TestExifNormalization(t *testing.T) {
	require.Equal(t, "Make", NormalizeExifKey("exif:Make"))
	require.Equal(t, "DateTimeOriginal", NormalizeExifKey("exif:DateTimeOriginal"))
	require.Equal(t, "Make", NormalizeExifKey("exif-ifd0-Make"))
	require.Equal(t, "DateTimeOriginal", NormalizeExifKey("exif-ifd2-DateTimeOriginal"))
	require.Equal(t, "", NormalizeExifKey("exif-data"))

	require.Equal(t, "TestCamera", NormalizeExifValue("TestCamera (TestCamera, ASCII, 11 components, 11 bytes)"))
	require.Equal(t, "2026:12:27 13:51:00", NormalizeExifValue("2026:12:27 13:51:00 (2026:12:27 13:51:00, ASCII, 20 components, 20 bytes)"))
	require.Equal(t, "1", NormalizeExifValue("1 (Top-left, Short, 1 components, 2 bytes)"))
	require.Equal(t, "72/1", NormalizeExifValue("72/1 (72, Rational, 1 components, 8 bytes)"))
	require.Equal(t, "TestCamera", NormalizeExifValue("TestCamera"))

	require.Equal(t, "TopLeft", ExifOrientationName(1))
	require.Equal(t, "RightTop", ExifOrientationName(6))
	require.Equal(t, "", ExifOrientationName(0))

	props := map[string]any{
		"exif:Make":             "TestCamera",
		"exif:DateTimeOriginal": "2026:12:27 13:50:00",
		"jpeg:sampling-factor":  "2x2,1x1,1x1",
	}
	exif := ExtractExifFromProperties(props)
	require.Equal(t, map[string]string{
		"Make":             "TestCamera",
		"DateTimeOriginal": "2026:12:27 13:50:00",
	}, exif)
}
