// Copyright 2026 Juergen Enge, info-age GmbH, Basel. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package indexer

import (
	"context"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"emperror.dev/errors"
	"github.com/jotadrilo/exif"
)

const maxExifTagValues = 32

var exifTagNames = map[uint16]string{
	// IFD0 / IFD1
	exif.TagImageWidth:                  "ImageWidth",
	exif.TagImageLength:                 "ImageLength",
	exif.TagImageDescription:            "ImageDescription",
	exif.TagMake:                        "Make",
	exif.TagModel:                       "Model",
	exif.TagOrientation:                 "Orientation",
	exif.TagXResolution:                 "XResolution",
	exif.TagYResolution:                 "YResolution",
	exif.TagResolutionUnit:              "ResolutionUnit",
	exif.TagSoftware:                    "Software",
	exif.TagDateTime:                    "DateTime",
	exif.TagArtist:                      "Artist",
	exif.TagJPEGInterchangeFormat:       "JPEGInterchangeFormat",
	exif.TagJPEGInterchangeFormatLength: "JPEGInterchangeFormatLength",
	exif.TagCopyright:                   "Copyright",
	exif.TagExifIFDPointer:              "ExifIFDPointer",
	exif.TagGPSIFDPointer:               "GPSIFDPointer",

	// Exif IFD
	exif.TagExposureTime:        "ExposureTime",
	exif.TagFNumber:             "FNumber",
	exif.TagISOSpeedRatings:     "ISOSpeedRatings",
	exif.TagExifVersion:         "ExifVersion",
	exif.TagDateTimeOriginal:    "DateTimeOriginal",
	exif.TagDateTimeDigitized:   "DateTimeDigitized",
	exif.TagOffsetTime:          "OffsetTime",
	exif.TagOffsetTimeOriginal:  "OffsetTimeOriginal",
	exif.TagOffsetTimeDigitized: "OffsetTimeDigitized",
	exif.TagFocalLength:         "FocalLength",
	exif.TagMakerNote:           "MakerNote",
	exif.TagUserComment:         "UserComment",
	exif.TagSubSecTime:          "SubSecTime",
	exif.TagSubSecTimeOriginal:  "SubSecTimeOriginal",
	exif.TagPixelXDimension:     "PixelXDimension",
	exif.TagPixelYDimension:     "PixelYDimension",
	exif.TagInteropIFDPointer:   "InteropIFDPointer",
	exif.TagImageUniqueID:       "ImageUniqueID",
	exif.TagCameraOwnerName:     "CameraOwnerName",
	exif.TagBodySerialNumber:    "BodySerialNumber",
	exif.TagLensMake:            "LensMake",
	exif.TagLensModel:           "LensModel",

	// GPS IFD
	exif.TagGPSVersionID:    "GPSVersionID",
	exif.TagGPSLatitudeRef:  "GPSLatitudeRef",
	exif.TagGPSLatitude:     "GPSLatitude",
	exif.TagGPSLongitudeRef: "GPSLongitudeRef",
	exif.TagGPSLongitude:    "GPSLongitude",
	exif.TagGPSAltitudeRef:  "GPSAltitudeRef",
	exif.TagGPSAltitude:     "GPSAltitude",
	exif.TagGPSTimeStamp:    "GPSTimeStamp",
	exif.TagGPSStatus:       "GPSStatus",
	exif.TagGPSImgDirection: "GPSImgDirection",
	exif.TagGPSDateStamp:    "GPSDateStamp",
}

// ExifGPS represents GPS coordinates extracted from EXIF metadata.
type ExifGPS struct {
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	Altitude    float64 `json:"altitude,omitempty"`
	HasAltitude bool    `json:"has_altitude,omitempty"`
}

// ExifTag represents a single decoded EXIF tag entry.
type ExifTag struct {
	IFD   string `json:"ifd"`
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Type  string `json:"type"`
	Count uint32 `json:"count"`
	Value any    `json:"value,omitempty"`
}

// ExifMetadata represents the structured EXIF metadata stored in ResultV2.Metadata.
type ExifMetadata struct {
	ByteOrder        string    `json:"byte_order,omitempty"`
	Orientation      int       `json:"orientation"`
	Width            int       `json:"width,omitempty"`
	Height           int       `json:"height,omitempty"`
	Make             string    `json:"make,omitempty"`
	Model            string    `json:"model,omitempty"`
	DateTimeOriginal string    `json:"datetime_original,omitempty"`
	HasTimeOffset    bool      `json:"has_time_offset,omitempty"`
	GPS              *ExifGPS  `json:"gps,omitempty"`
	Tags             []ExifTag `json:"tags,omitempty"`
}

// ActionExif extracts EXIF metadata from JPEG, TIFF, PNG, and WebP images using github.com/jotadrilo/exif.
type ActionExif struct {
	name        string
	decoder     exif.Decoder
	includeTags bool
}

// NewActionExif creates and registers a new ActionExif instance with the dispatcher.
func NewActionExif(name string, conf ConfigExif, ad *ActionDispatcher) Action {
	if name == "" {
		name = NameExif
	}
	ae := &ActionExif{
		name: name,
		decoder: exif.Decoder{
			MaxMetadata: conf.MaxMetadata,
			MaxTIFF:     conf.MaxTIFF,
			MaxScan:     conf.MaxScan,
		},
		includeTags: conf.IncludeTags,
	}
	if ad != nil {
		ad.RegisterAction(ae)
	}
	return ae
}

// CanHandle determines if the action can process the file based on extension or media type.
func (ae *ActionExif) CanHandle(contentType string, filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	if slices.Contains([]string{".jpg", ".jpeg", ".jpe", ".tif", ".tiff", ".png", ".webp"}, ext) {
		return true
	}
	if contentType == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return slices.Contains([]string{
		"image/jpeg",
		"image/jpg",
		"image/tiff",
		"image/x-tiff",
		"image/png",
		"image/webp",
	}, mediaType)
}

func (ae *ActionExif) GetWeight() uint {
	return 20
}

func (ae *ActionExif) GetCaps() ActionCapability {
	return ACTFILEHEAD | ACTSTREAM
}

func (ae *ActionExif) GetName() string {
	return ae.name
}

// Stream reads EXIF metadata from the provided io.Reader stream.
func (ae *ActionExif) Stream(ctx context.Context, _ string, reader io.Reader, _ string) (*ResultV2, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	x, err := ae.decoder.Decode(reader)
	if err != nil {
		if errors.Is(err, exif.ErrNoExif) {
			return NewResultV2(), nil
		}
		if errors.Is(err, exif.ErrUnknownFormat) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "cannot decode EXIF metadata")
	}

	result := NewResultV2()
	meta := buildExifMetadata(x, ae.includeTags)
	if meta.Width > 0 && meta.Height > 0 {
		result.Width = uint(meta.Width)
		result.Height = uint(meta.Height)
	}
	result.Metadata[ae.GetName()] = meta
	return result, nil
}

// DoV2 reads EXIF metadata directly from a local file on disk.
// Because *os.File implements io.Seeker, the decoder skips pixel data without reading the whole file.
func (ae *ActionExif) DoV2(ctx context.Context, filename string) (*ResultV2, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(filename)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot open file '%s'", filename)
	}
	defer func() {
		_ = f.Close()
	}()
	return ae.Stream(ctx, "", f, filename)
}

func buildExifMetadata(x exif.Exif, includeTags bool) *ExifMetadata {
	meta := &ExifMetadata{
		Orientation: x.Orientation(),
		Make:        x.Make(),
		Model:       x.Model(),
	}
	if bo := x.ByteOrder(); bo != nil {
		meta.ByteOrder = bo.String()
	}
	if w, h, ok := x.Dimensions(); ok && w > 0 && h > 0 {
		meta.Width = w
		meta.Height = h
	}
	if t, hasOffset, ok := x.DateTimeOriginal(); ok {
		meta.DateTimeOriginal = t.Format(time.RFC3339Nano)
		meta.HasTimeOffset = hasOffset
	}
	if g, ok := x.GPS(); ok {
		meta.GPS = &ExifGPS{
			Latitude:    g.Latitude,
			Longitude:   g.Longitude,
			Altitude:    g.Altitude,
			HasAltitude: g.HasAltitude,
		}
	}
	if includeTags {
		for tag := range x.Tags() {
			if !tag.Valid() {
				continue
			}
			entry := ExifTag{
				IFD:   tag.IFD.String(),
				ID:    fmt.Sprintf("0x%04X", tag.ID),
				Name:  exifTagNames[tag.ID],
				Type:  tag.Type.String(),
				Count: tag.Count,
				Value: decodeExifTagValue(tag),
			}
			meta.Tags = append(meta.Tags, entry)
		}
	}
	return meta
}

func decodeExifTagValue(tag exif.Tag) any {
	switch tag.Type {
	case exif.ASCII:
		s, err := tag.Text()
		if err != nil {
			return nil
		}
		return s
	case exif.Byte, exif.SByte, exif.Short, exif.SShort, exif.Long, exif.SLong, exif.IFDType, exif.Long8, exif.SLong8, exif.IFD8:
		if tag.Count == 0 || tag.Count > maxExifTagValues {
			return nil
		}
		if tag.Count == 1 {
			v, err := tag.Int(0)
			if err != nil {
				return nil
			}
			return v
		}
		vals := make([]int64, 0, tag.Count)
		for i := range int(tag.Count) {
			v, err := tag.Int(i)
			if err != nil {
				return nil
			}
			vals = append(vals, v)
		}
		return vals
	case exif.Rational, exif.SRational:
		if tag.Count == 0 || tag.Count > maxExifTagValues {
			return nil
		}
		if tag.Count == 1 {
			num, den, err := tag.Rat(0)
			if err != nil {
				return nil
			}
			return fmt.Sprintf("%d/%d", num, den)
		}
		vals := make([]string, 0, tag.Count)
		for i := range int(tag.Count) {
			num, den, err := tag.Rat(i)
			if err != nil {
				return nil
			}
			vals = append(vals, fmt.Sprintf("%d/%d", num, den))
		}
		return vals
	case exif.Float, exif.Double:
		if tag.Count == 0 || tag.Count > maxExifTagValues {
			return nil
		}
		if tag.Count == 1 {
			v, err := tag.Float(0)
			if err != nil {
				return nil
			}
			return v
		}
		vals := make([]float64, 0, tag.Count)
		for i := range int(tag.Count) {
			v, err := tag.Float(i)
			if err != nil {
				return nil
			}
			vals = append(vals, v)
		}
		return vals
	case exif.Undefined:
		if tag.ID == exif.TagExifVersion {
			raw := tag.Bytes()
			if isPrintableASCII(raw) {
				return string(raw)
			}
		}
		return nil
	default:
		return nil
	}
}

func isPrintableASCII(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

var (
	_ Action = &ActionExif{}
)
