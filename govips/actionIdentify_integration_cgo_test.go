//go:build cgo && govips

package govips

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/je4/utils/v2/pkg/zLogger"
	core "github.com/ocfl-archive/indexer/v3/pkg/indexer"
	"github.com/ocfl-archive/indexer/v3/pkg/util"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.ub.unibas.ch/config/pkg/types"
)

func createTestJPEGWithExif(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	img.Set(0, 0, color.RGBA{R: 255, G: 128, B: 0, A: 255})
	var jpegBuf bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: 90}))
	rawJPEG := jpegBuf.Bytes()
	require.True(t, len(rawJPEG) > 2 && rawJPEG[0] == 0xFF && rawJPEG[1] == 0xD8)

	// Build a minimal little-endian EXIF/TIFF payload with IFD0 and Exif sub-IFD.
	var tiff bytes.Buffer
	tiff.WriteString("II")
	require.NoError(t, binary.Write(&tiff, binary.LittleEndian, uint16(42)))
	require.NoError(t, binary.Write(&tiff, binary.LittleEndian, uint32(8))) // IFD0 offset

	type exifEntry struct {
		tag   uint16
		typ   uint16
		count uint32
		val   uint32
		data  []byte
	}

	makeStr := []byte("TestCamera\x00")
	modelStr := []byte("GoVips-1000\x00")
	softStr := []byte("indexer-test\x00")
	dtStr := []byte("2026:12:27 13:51:00\x00")
	dtOrigStr := []byte("2026:12:27 13:50:00\x00")

	ifd0Entries := []exifEntry{
		{tag: 0x010F, typ: 2, count: uint32(len(makeStr)), data: makeStr},   // Make
		{tag: 0x0110, typ: 2, count: uint32(len(modelStr)), data: modelStr}, // Model
		{tag: 0x0112, typ: 3, count: 1, val: 1},                             // Orientation (SHORT=3)
		{tag: 0x0131, typ: 2, count: uint32(len(softStr)), data: softStr},   // Software
		{tag: 0x0132, typ: 2, count: uint32(len(dtStr)), data: dtStr},       // DateTime
		{tag: 0x8769, typ: 4, count: 1},                                     // ExifIFD pointer (LONG=4)
	}
	exifIFDEntries := []exifEntry{
		{tag: 0x9003, typ: 2, count: uint32(len(dtOrigStr)), data: dtOrigStr}, // DateTimeOriginal
	}

	// Layout:
	// 8: IFD0 (2 + len*12 + 4)
	// after IFD0: ExifIFD (2 + len*12 + 4)
	// after ExifIFD: string data area
	ifd0Offset := uint32(8)
	ifd0Size := uint32(2 + len(ifd0Entries)*12 + 4)
	exifIFDOffset := ifd0Offset + ifd0Size
	exifIFDSize := uint32(2 + len(exifIFDEntries)*12 + 4)
	dataOffset := exifIFDOffset + exifIFDSize

	var dataBuf bytes.Buffer
	writeIFD := func(entries []exifEntry) {
		require.NoError(t, binary.Write(&tiff, binary.LittleEndian, uint16(len(entries))))
		for _, e := range entries {
			require.NoError(t, binary.Write(&tiff, binary.LittleEndian, e.tag))
			require.NoError(t, binary.Write(&tiff, binary.LittleEndian, e.typ))
			require.NoError(t, binary.Write(&tiff, binary.LittleEndian, e.count))
			switch {
			case e.tag == 0x8769:
				require.NoError(t, binary.Write(&tiff, binary.LittleEndian, exifIFDOffset))
			case len(e.data) > 4:
				off := dataOffset + uint32(dataBuf.Len())
				require.NoError(t, binary.Write(&tiff, binary.LittleEndian, off))
				dataBuf.Write(e.data)
			case len(e.data) > 0:
				var inline [4]byte
				copy(inline[:], e.data)
				tiff.Write(inline[:])
			default:
				require.NoError(t, binary.Write(&tiff, binary.LittleEndian, e.val))
			}
		}
		require.NoError(t, binary.Write(&tiff, binary.LittleEndian, uint32(0))) // next IFD = 0
	}

	writeIFD(ifd0Entries)
	writeIFD(exifIFDEntries)
	tiff.Write(dataBuf.Bytes())

	var app1Payload bytes.Buffer
	app1Payload.WriteString("Exif\x00\x00")
	app1Payload.Write(tiff.Bytes())

	var out bytes.Buffer
	out.Write(rawJPEG[:2]) // SOI
	out.Write([]byte{0xFF, 0xE1})
	require.NoError(t, binary.Write(&out, binary.BigEndian, uint16(app1Payload.Len()+2)))
	out.Write(app1Payload.Bytes())
	out.Write(rawJPEG[2:])
	return out.Bytes()
}

func TestGoVips_Integration_InitIndexerAndDispatcher(t *testing.T) {
	config := &core.Config{
		ImageMagick: core.ConfigImageMagick{
			Enabled: true,
			Timeout: types.Duration(10 * time.Second),
		},
	}
	log := zerolog.New(io.Discard)
	var logger zLogger.ZLogger = &log

	idx, actions, closer, err := util.InitIndexer(config, logger)
	require.NoError(t, err)
	require.NotNil(t, idx)
	require.NotNil(t, closer)
	defer func() {
		require.NoError(t, closer.Close())
	}()
	require.Contains(t, actions, core.NameIdentify)

	t.Run("PNG", func(t *testing.T) {
		data := createTestPNG(t, 12, 8)
		result, err := idx.ActionDispatcher().StreamContext(
			context.Background(),
			bytes.NewReader(data),
			[]string{"sample.png"},
			actions,
		)
		require.NoError(t, err)
		require.NotNil(t, result)

		require.Equal(t, uint(12), result.Width)
		require.Equal(t, uint(8), result.Height)
		require.Equal(t, "image", result.Type)
		require.Equal(t, "PNG", result.Subtype)
		require.Contains(t, result.Mimetypes, "image/png")

		meta, ok := result.Metadata[core.NameIdentify].(IdentifyMetadata)
		require.True(t, ok, "expected IdentifyMetadata in result.Metadata[%q]", core.NameIdentify)
		require.Equal(t, "govips", meta.Engine)
		require.Equal(t, "sample.png", meta.Name)
		require.Equal(t, 12, meta.Width)
		require.Equal(t, 8, meta.Height)
		require.Equal(t, "PNG", meta.Format)
		require.Equal(t, "image/png", meta.MimeType)
		require.Equal(t, "uchar", meta.BandFormat)
		require.Equal(t, "srgb", meta.Colorspace)
		require.Equal(t, "none", meta.Coding)
		require.NotEmpty(t, meta.Fields)

		jsonBytes, err := json.MarshalIndent(result, "", "  ")
		require.NoError(t, err)
		t.Logf("Identify (govips) PNG JSON result:\n%s", string(jsonBytes))
	})

	t.Run("JPEG_WithExif", func(t *testing.T) {
		data := createTestJPEGWithExif(t, 24, 16)
		result, err := idx.ActionDispatcher().StreamContext(
			context.Background(),
			bytes.NewReader(data),
			[]string{"sample_exif.jpg"},
			actions,
		)
		require.NoError(t, err)
		require.NotNil(t, result)

		require.Equal(t, uint(24), result.Width)
		require.Equal(t, uint(16), result.Height)
		require.Equal(t, "image", result.Type)
		require.Equal(t, "JPEG", result.Subtype)
		require.Contains(t, result.Mimetypes, "image/jpeg")

		meta, ok := result.Metadata[core.NameIdentify].(IdentifyMetadata)
		require.True(t, ok, "expected IdentifyMetadata in result.Metadata[%q]", core.NameIdentify)
		require.Equal(t, "govips", meta.Engine)
		require.True(t, meta.HasExif, "expected HasExif to be true")
		require.NotEmpty(t, meta.Exif, "expected extracted EXIF tags")
		require.Equal(t, "TestCamera", meta.Exif["Make"])
		require.Equal(t, "GoVips-1000", meta.Exif["Model"])
		require.Equal(t, "2026:12:27 13:50:00", meta.Exif["DateTimeOriginal"])
		require.Equal(t, "TopLeft", meta.Orientation)
		require.Equal(t, "uchar", meta.BandFormat)
		require.Equal(t, "srgb", meta.Colorspace)

		jsonBytes, err := json.MarshalIndent(result, "", "  ")
		require.NoError(t, err)
		t.Logf("Identify (govips) JPEG EXIF JSON result:\n%s", string(jsonBytes))
	})

	t.Run("RepoJPEG_MemoriavLogo", func(t *testing.T) {
		logoPath := filepath.Join("..", "web", "static", "memoriav_logo_400x400.jpg")
		data, err := os.ReadFile(logoPath)
		if os.IsNotExist(err) {
			t.Skipf("sample image %s not found", logoPath)
		}
		require.NoError(t, err)

		result, err := idx.ActionDispatcher().StreamContext(
			context.Background(),
			bytes.NewReader(data),
			[]string{"memoriav_logo_400x400.jpg"},
			actions,
		)
		require.NoError(t, err)
		require.NotNil(t, result)

		jsonBytes, err := json.MarshalIndent(result, "", "  ")
		require.NoError(t, err)
		t.Logf("Identify (govips) memoriav_logo_400x400.jpg JSON result:\n%s", string(jsonBytes))
	})
}
