package indexer

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testIFDEntry struct {
	tag   uint16
	typ   uint16
	count uint32
	data  []byte
}

func buildTestTIFF(entries0, exifEntries, gpsEntries []testIFDEntry) []byte {
	var buf bytes.Buffer
	// Little-endian TIFF header
	buf.Write([]byte{'I', 'I'})
	_ = binary.Write(&buf, binary.LittleEndian, uint16(42))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(8))

	writeIFD := func(entries []testIFDEntry) {
		_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))
		entryStart := buf.Len()
		// Reserve space for entries + next IFD offset (4 bytes)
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
		// next IFD offset remains 0
	}

	// Copy IFD0 so we can patch sub-IFD pointers
	ifd0 := make([]testIFDEntry, len(entries0))
	copy(ifd0, entries0)
	exifPtrIdx := -1
	gpsPtrIdx := -1
	if len(exifEntries) > 0 {
		exifPtrIdx = len(ifd0)
		ifd0 = append(ifd0, testIFDEntry{tag: 0x8769, typ: 4, count: 1, data: make([]byte, 4)})
	}
	if len(gpsEntries) > 0 {
		gpsPtrIdx = len(ifd0)
		ifd0 = append(ifd0, testIFDEntry{tag: 0x8825, typ: 4, count: 1, data: make([]byte, 4)})
	}

	ifd0EntryStart := buf.Len() + 2
	writeIFD(ifd0)

	if exifPtrIdx >= 0 {
		exifOff := uint32(buf.Len())
		raw := buf.Bytes()
		pos := ifd0EntryStart + exifPtrIdx*12 + 8
		binary.LittleEndian.PutUint32(raw[pos:pos+4], exifOff)
		writeIFD(exifEntries)
	}
	if gpsPtrIdx >= 0 {
		gpsOff := uint32(buf.Len())
		raw := buf.Bytes()
		pos := ifd0EntryStart + gpsPtrIdx*12 + 8
		binary.LittleEndian.PutUint32(raw[pos:pos+4], gpsOff)
		writeIFD(gpsEntries)
	}

	return buf.Bytes()
}

func u16Bytes(v uint16) []byte {
	b := make([]byte, 2)
	binary.LittleEndian.PutUint16(b, v)
	return b
}

func u32Bytes(v uint32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return b
}

func ratBytes(pairs [][2]uint32) []byte {
	b := make([]byte, len(pairs)*8)
	for i, p := range pairs {
		binary.LittleEndian.PutUint32(b[i*8:i*8+4], p[0])
		binary.LittleEndian.PutUint32(b[i*8+4:i*8+8], p[1])
	}
	return b
}

func asciiBytes(s string) []byte {
	return append([]byte(s), 0)
}

func buildTestJPEGWithExif() []byte {
	ifd0 := []testIFDEntry{
		{tag: 0x010F, typ: 2, count: uint32(len("TestMake") + 1), data: asciiBytes("TestMake")},
		{tag: 0x0110, typ: 2, count: uint32(len("TestModel") + 1), data: asciiBytes("TestModel")},
		{tag: 0x0112, typ: 3, count: 1, data: u16Bytes(6)},
	}
	exifIFD := []testIFDEntry{
		{tag: 0x9000, typ: 7, count: 4, data: []byte("0231")},
		{tag: 0x9003, typ: 2, count: uint32(len("2025:06:15 14:30:00") + 1), data: asciiBytes("2025:06:15 14:30:00")},
		{tag: 0x9011, typ: 2, count: uint32(len("+02:00") + 1), data: asciiBytes("+02:00")},
		{tag: 0xA002, typ: 4, count: 1, data: u32Bytes(1920)},
		{tag: 0xA003, typ: 4, count: 1, data: u32Bytes(1080)},
	}
	gpsIFD := []testIFDEntry{
		{tag: 0x0001, typ: 2, count: 2, data: asciiBytes("N")},
		{tag: 0x0002, typ: 5, count: 3, data: ratBytes([][2]uint32{{47, 1}, {33, 1}, {30, 1}})},
		{tag: 0x0003, typ: 2, count: 2, data: asciiBytes("E")},
		{tag: 0x0004, typ: 5, count: 3, data: ratBytes([][2]uint32{{7, 1}, {35, 1}, {0, 1}})},
		{tag: 0x0005, typ: 1, count: 1, data: []byte{0}},
		{tag: 0x0006, typ: 5, count: 1, data: ratBytes([][2]uint32{{260, 1}})},
	}

	tiff := buildTestTIFF(ifd0, exifIFD, gpsIFD)
	app1Payload := append([]byte("Exif\x00\x00"), tiff...)

	var jpeg bytes.Buffer
	jpeg.Write([]byte{0xFF, 0xD8}) // SOI
	jpeg.Write([]byte{0xFF, 0xE1}) // APP1
	_ = binary.Write(&jpeg, binary.BigEndian, uint16(len(app1Payload)+2))
	jpeg.Write(app1Payload)
	jpeg.Write([]byte{0xFF, 0xD9}) // EOI
	return jpeg.Bytes()
}

func buildTestJPEGWithoutExif() []byte {
	return []byte{0xFF, 0xD8, 0xFF, 0xD9}
}

func TestActionExif_CanHandle(t *testing.T) {
	ae := NewActionExif(NameExif, ConfigExif{}, nil)

	assert.True(t, ae.CanHandle("image/jpeg", "photo.bin"))
	assert.True(t, ae.CanHandle("image/jpeg; charset=binary", ""))
	assert.True(t, ae.CanHandle("image/png", ""))
	assert.True(t, ae.CanHandle("image/tiff", ""))
	assert.True(t, ae.CanHandle("image/webp", ""))
	assert.True(t, ae.CanHandle("application/octet-stream", "photo.JPG"))
	assert.True(t, ae.CanHandle("", "scan.tiff"))
	assert.True(t, ae.CanHandle("", "image.png"))
	assert.True(t, ae.CanHandle("", "image.webp"))

	assert.False(t, ae.CanHandle("text/plain", "notes.txt"))
	assert.False(t, ae.CanHandle("application/pdf", "doc.pdf"))
	assert.False(t, ae.CanHandle("invalid mime", "file.bin"))
	assert.False(t, ae.CanHandle("", "file.bin"))
}

func TestActionExif_Stream_WithExif(t *testing.T) {
	ad := NewActionDispatcher(nil)
	action := NewActionExif("", ConfigExif{Enabled: true, IncludeTags: true}, ad)
	assert.Equal(t, NameExif, action.GetName())
	assert.Equal(t, ACTFILEHEAD|ACTSTREAM, action.GetCaps())

	jpegData := buildTestJPEGWithExif()
	result, err := action.Stream(context.Background(), "image/jpeg", bytes.NewReader(jpegData), "photo.jpg")
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, uint(1920), result.Width)
	assert.Equal(t, uint(1080), result.Height)

	meta, ok := GetMetadata[*ExifMetadata](result, NameExif)
	require.True(t, ok)
	require.NotNil(t, meta)

	assert.Equal(t, "LittleEndian", meta.ByteOrder)
	assert.Equal(t, 6, meta.Orientation)
	assert.Equal(t, 1920, meta.Width)
	assert.Equal(t, 1080, meta.Height)
	assert.Equal(t, "TestMake", meta.Make)
	assert.Equal(t, "TestModel", meta.Model)
	assert.True(t, meta.HasTimeOffset)
	assert.Contains(t, meta.DateTimeOriginal, "2025-06-15T14:30:00+02:00")

	require.NotNil(t, meta.GPS)
	assert.InDelta(t, 47.558333, meta.GPS.Latitude, 0.001)
	assert.InDelta(t, 7.583333, meta.GPS.Longitude, 0.001)
	assert.True(t, meta.GPS.HasAltitude)
	assert.InDelta(t, 260.0, meta.GPS.Altitude, 0.001)

	require.NotEmpty(t, meta.Tags)
	foundMake := false
	foundVersion := false
	for _, tag := range meta.Tags {
		if tag.Name == "Make" && tag.Value == "TestMake" {
			foundMake = true
		}
		if tag.Name == "ExifVersion" && tag.Value == "0231" {
			foundVersion = true
		}
	}
	assert.True(t, foundMake, "expected Make tag in decoded tags")
	assert.True(t, foundVersion, "expected ExifVersion tag in decoded tags")
}

func TestActionExif_Stream_NoTagsByDefault(t *testing.T) {
	action := NewActionExif(NameExif, ConfigExif{Enabled: true, IncludeTags: false}, nil)
	jpegData := buildTestJPEGWithExif()

	result, err := action.Stream(context.Background(), "image/jpeg", bytes.NewReader(jpegData), "photo.jpg")
	require.NoError(t, err)
	require.NotNil(t, result)

	meta, ok := GetMetadata[*ExifMetadata](result, NameExif)
	require.True(t, ok)
	assert.Empty(t, meta.Tags)
	assert.Equal(t, "TestMake", meta.Make)
}

func TestActionExif_Stream_EdgeCases(t *testing.T) {
	action := NewActionExif(NameExif, ConfigExif{Enabled: true}, nil)

	t.Run("jpeg without exif returns empty result", func(t *testing.T) {
		res, err := action.Stream(context.Background(), "image/jpeg", bytes.NewReader(buildTestJPEGWithoutExif()), "noexif.jpg")
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.NotContains(t, res.Metadata, NameExif)
	})

	t.Run("unknown format returns nil result without error", func(t *testing.T) {
		res, err := action.Stream(context.Background(), "image/jpeg", bytes.NewReader([]byte("not an image")), "fake.jpg")
		require.NoError(t, err)
		assert.Nil(t, res)
	})

	t.Run("canceled context returns error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		res, err := action.Stream(ctx, "image/jpeg", bytes.NewReader(buildTestJPEGWithExif()), "photo.jpg")
		assert.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, res)
	})
}

func TestActionExif_DoV2_And_Dispatcher(t *testing.T) {
	jpegData := buildTestJPEGWithExif()
	filePath := filepath.Join(t.TempDir(), "sample.jpg")
	require.NoError(t, os.WriteFile(filePath, jpegData, 0o600))

	ad := NewActionDispatcher(nil)
	action := NewActionExif(NameExif, ConfigExif{Enabled: true}, ad)

	res, err := action.DoV2(context.Background(), filePath)
	require.NoError(t, err)
	require.NotNil(t, res)
	meta, ok := GetMetadata[*ExifMetadata](res, NameExif)
	require.True(t, ok)
	assert.Equal(t, "TestModel", meta.Model)

	// Full dispatcher StreamContext fan-out
	streamRes, err := ad.StreamContext(context.Background(), bytes.NewReader(jpegData), []string{"sample.jpg"}, []string{NameExif})
	require.NoError(t, err)
	require.NotNil(t, streamRes)
	assert.Empty(t, streamRes.Errors)
	assert.Equal(t, uint(1920), streamRes.Width)
	assert.Equal(t, uint(1080), streamRes.Height)
	_, ok = GetMetadata[*ExifMetadata](streamRes, NameExif)
	assert.True(t, ok)
}
