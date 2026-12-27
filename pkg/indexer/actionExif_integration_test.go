package indexer_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/je4/utils/v2/pkg/zLogger"
	"github.com/ocfl-archive/indexer/v3/pkg/indexer"
	"github.com/ocfl-archive/indexer/v3/pkg/util"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func createRichTestJPEGWithExifAndGPS(t *testing.T) []byte {
	t.Helper()
	baseJPEG := createTestJPEGWithExif(t, 64, 48)
	// Strip existing APP1 segment from createTestJPEGWithExif so we can embed a richer one.
	require.True(t, len(baseJPEG) > 4 && baseJPEG[0] == 0xFF && baseJPEG[1] == 0xD8 && baseJPEG[2] == 0xFF && baseJPEG[3] == 0xE1)
	oldLen := int(binary.BigEndian.Uint16(baseJPEG[4:6]))
	rest := baseJPEG[4+oldLen:]

	type entry struct {
		tag   uint16
		typ   uint16
		count uint32
		data  []byte
	}
	u16 := func(v uint16) []byte {
		b := make([]byte, 2)
		binary.LittleEndian.PutUint16(b, v)
		return b
	}
	u32 := func(v uint32) []byte {
		b := make([]byte, 4)
		binary.LittleEndian.PutUint32(b, v)
		return b
	}
	rat := func(pairs [][2]uint32) []byte {
		b := make([]byte, len(pairs)*8)
		for i, p := range pairs {
			binary.LittleEndian.PutUint32(b[i*8:i*8+4], p[0])
			binary.LittleEndian.PutUint32(b[i*8+4:i*8+8], p[1])
		}
		return b
	}

	buildTIFF := func(ifd0In, exifIn, gpsIn []entry) []byte {
		var buf bytes.Buffer
		buf.WriteString("II")
		require.NoError(t, binary.Write(&buf, binary.LittleEndian, uint16(42)))
		require.NoError(t, binary.Write(&buf, binary.LittleEndian, uint32(8)))

		writeIFD := func(entries []entry) {
			require.NoError(t, binary.Write(&buf, binary.LittleEndian, uint16(len(entries))))
			entryStart := buf.Len()
			buf.Write(make([]byte, len(entries)*12+4))
			raw := buf.Bytes()
			for i, e := range entries {
				off := entryStart + i*12
				binary.LittleEndian.PutUint16(raw[off:off+2], e.tag)
				binary.LittleEndian.PutUint16(raw[off+2:off+4], e.typ)
				binary.LittleEndian.PutUint32(raw[off+4:off+8], e.count)
				if len(e.data) <= 4 {
					copy(raw[off+8:off+12], e.data)
				} else {
					dataOff := uint32(buf.Len())
					binary.LittleEndian.PutUint32(raw[off+8:off+12], dataOff)
					buf.Write(e.data)
					if len(e.data)%2 != 0 {
						buf.WriteByte(0)
					}
					raw = buf.Bytes()
				}
			}
		}

		ifd0 := append([]entry(nil), ifd0In...)
		exifPtrIdx, gpsPtrIdx := -1, -1
		if len(exifIn) > 0 {
			exifPtrIdx = len(ifd0)
			ifd0 = append(ifd0, entry{tag: 0x8769, typ: 4, count: 1, data: make([]byte, 4)})
		}
		if len(gpsIn) > 0 {
			gpsPtrIdx = len(ifd0)
			ifd0 = append(ifd0, entry{tag: 0x8825, typ: 4, count: 1, data: make([]byte, 4)})
		}

		ifd0EntryStart := buf.Len() + 2
		writeIFD(ifd0)

		if exifPtrIdx >= 0 {
			off := uint32(buf.Len())
			raw := buf.Bytes()
			pos := ifd0EntryStart + exifPtrIdx*12 + 8
			binary.LittleEndian.PutUint32(raw[pos:pos+4], off)
			writeIFD(exifIn)
		}
		if gpsPtrIdx >= 0 {
			off := uint32(buf.Len())
			raw := buf.Bytes()
			pos := ifd0EntryStart + gpsPtrIdx*12 + 8
			binary.LittleEndian.PutUint32(raw[pos:pos+4], off)
			writeIFD(gpsIn)
		}
		return buf.Bytes()
	}

	makeBytes := []byte("Canon\x00")
	modelBytes := []byte("EOS R5\x00")
	softBytes := []byte("indexer-exif-integration-test\x00")
	dtBytes := []byte("2026:12:27 14:10:00\x00")
	offsetBytes := []byte("+01:00\x00")

	ifd0 := []entry{
		{tag: 0x010F, typ: 2, count: uint32(len(makeBytes)), data: makeBytes},   // Make
		{tag: 0x0110, typ: 2, count: uint32(len(modelBytes)), data: modelBytes}, // Model
		{tag: 0x0112, typ: 3, count: 1, data: u16(6)},                           // Orientation (Rotate 90 CW)
		{tag: 0x0131, typ: 2, count: uint32(len(softBytes)), data: softBytes},   // Software
		{tag: 0x0132, typ: 2, count: uint32(len(dtBytes)), data: dtBytes},       // DateTime
	}
	exifIFD := []entry{
		{tag: 0x9000, typ: 7, count: 4, data: []byte("0232")},                     // ExifVersion
		{tag: 0x9003, typ: 2, count: uint32(len(dtBytes)), data: dtBytes},         // DateTimeOriginal
		{tag: 0x9011, typ: 2, count: uint32(len(offsetBytes)), data: offsetBytes}, // OffsetTimeOriginal
		{tag: 0xA002, typ: 4, count: 1, data: u32(4000)},                          // PixelXDimension
		{tag: 0xA003, typ: 4, count: 1, data: u32(3000)},                          // PixelYDimension
		{tag: 0x829A, typ: 5, count: 1, data: rat([][2]uint32{{1, 250}})},         // ExposureTime
		{tag: 0x829D, typ: 5, count: 1, data: rat([][2]uint32{{28, 10}})},         // FNumber
		{tag: 0x8827, typ: 3, count: 1, data: u16(400)},                           // ISOSpeedRatings
		{tag: 0x920A, typ: 5, count: 1, data: rat([][2]uint32{{50, 1}})},          // FocalLength
	}
	gpsIFD := []entry{
		{tag: 0x0001, typ: 2, count: 2, data: []byte("N\x00")},                                 // GPSLatitudeRef
		{tag: 0x0002, typ: 5, count: 3, data: rat([][2]uint32{{47, 1}, {33, 1}, {2916, 100}})}, // GPSLatitude (Basel ~47.5581)
		{tag: 0x0003, typ: 2, count: 2, data: []byte("E\x00")},                                 // GPSLongitudeRef
		{tag: 0x0004, typ: 5, count: 3, data: rat([][2]uint32{{7, 1}, {35, 1}, {1644, 100}})},  // GPSLongitude (Basel ~7.5879)
		{tag: 0x0005, typ: 1, count: 1, data: []byte{0}},                                       // GPSAltitudeRef (above sea level)
		{tag: 0x0006, typ: 5, count: 1, data: rat([][2]uint32{{260, 1}})},                      // GPSAltitude (260 m)
	}

	tiff := buildTIFF(ifd0, exifIFD, gpsIFD)
	var app1 bytes.Buffer
	app1.WriteString("Exif\x00\x00")
	app1.Write(tiff)

	var out bytes.Buffer
	out.Write(baseJPEG[:2])
	out.Write([]byte{0xFF, 0xE1})
	require.NoError(t, binary.Write(&out, binary.BigEndian, uint16(app1.Len()+2)))
	out.Write(app1.Bytes())
	out.Write(rest)
	return out.Bytes()
}

func TestExif_Integration_InitIndexerAndDispatcher(t *testing.T) {
	config := &indexer.Config{
		Exif: indexer.ConfigExif{
			Enabled:     true,
			IncludeTags: true,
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
	require.Contains(t, actions, indexer.NameExif)

	t.Run("JPEG_WithExifAndGPS_Stream", func(t *testing.T) {
		data := createRichTestJPEGWithExifAndGPS(t)
		result, err := idx.ActionDispatcher().StreamContext(
			context.Background(),
			bytes.NewReader(data),
			[]string{"basel_photo.jpg"},
			actions,
		)
		require.NoError(t, err)
		require.NotNil(t, result)

		require.Equal(t, uint(4000), result.Width)
		require.Equal(t, uint(3000), result.Height)

		meta, ok := result.Metadata[indexer.NameExif].(*indexer.ExifMetadata)
		require.True(t, ok, "expected *indexer.ExifMetadata in result.Metadata[%q]", indexer.NameExif)
		require.Equal(t, "Canon", meta.Make)
		require.Equal(t, "EOS R5", meta.Model)
		require.Equal(t, 6, meta.Orientation)
		require.Equal(t, "2026-12-27T14:10:00+01:00", meta.DateTimeOriginal)
		require.True(t, meta.HasTimeOffset)
		require.NotNil(t, meta.GPS)
		require.InDelta(t, 47.5581, meta.GPS.Latitude, 0.001)
		require.InDelta(t, 7.5879, meta.GPS.Longitude, 0.001)
		require.True(t, meta.GPS.HasAltitude)
		require.InDelta(t, 260.0, meta.GPS.Altitude, 0.001)
		require.NotEmpty(t, meta.Tags)

		jsonBytes, err := json.MarshalIndent(result, "", "  ")
		require.NoError(t, err)
		t.Logf("EXIF JPEG_WithExifAndGPS (Stream) JSON result:\n%s", string(jsonBytes))
	})

	t.Run("JPEG_WithExifAndGPS_File", func(t *testing.T) {
		data := createRichTestJPEGWithExifAndGPS(t)
		tmpFile := filepath.Join(t.TempDir(), "basel_photo.jpg")
		require.NoError(t, os.WriteFile(tmpFile, data, 0o600))

		action := indexer.NewActionExif(indexer.NameExif, config.Exif, nil).(*indexer.ActionExif)
		result, err := action.DoV2(context.Background(), tmpFile)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, uint(4000), result.Width)
		require.Equal(t, uint(3000), result.Height)

		meta, ok := result.Metadata[indexer.NameExif].(*indexer.ExifMetadata)
		require.True(t, ok)
		require.Equal(t, "Canon", meta.Make)
		require.Equal(t, "EOS R5", meta.Model)
	})

	t.Run("PNG_NoExif", func(t *testing.T) {
		data := createTestPNG(t, 12, 8)
		result, err := idx.ActionDispatcher().StreamContext(
			context.Background(),
			bytes.NewReader(data),
			[]string{"sample.png"},
			actions,
		)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Empty(t, result.Metadata[indexer.NameExif])

		jsonBytes, err := json.MarshalIndent(result, "", "  ")
		require.NoError(t, err)
		t.Logf("EXIF PNG_NoExif JSON result:\n%s", string(jsonBytes))
	})

	t.Run("RealRepoJPEG", func(t *testing.T) {
		samplePath := filepath.Join("..", "..", "web", "static", "memoriav_logo_400x400.jpg")
		f, err := os.Open(samplePath)
		if err != nil {
			t.Skipf("sample image not found: %v", err)
		}
		defer func() { _ = f.Close() }()

		result, err := idx.ActionDispatcher().StreamContext(
			context.Background(),
			f,
			[]string{filepath.Base(samplePath)},
			actions,
		)
		require.NoError(t, err)
		require.NotNil(t, result)

		jsonBytes, err := json.MarshalIndent(result, "", "  ")
		require.NoError(t, err)
		t.Logf("EXIF RealRepoJPEG (%s) JSON result:\n%s", samplePath, string(jsonBytes))
	})
}
