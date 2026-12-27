package indexer

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reVipsExifKey   = regexp.MustCompile(`^exif-(?:ifd\d+-)?(.+)$`)
	reVipsExifValue = regexp.MustCompile(`^(.*) \(.*, [A-Za-z0-9 \-]+, \d+ components?, \d+ bytes?\)$`)
)

// IdentifyMetadata is the shared JSON structure emitted under ResultV2.Metadata[NameIdentify]
// by both the ImageMagick CLI backend and the govips (libvips) backend.
type IdentifyMetadata struct {
	Engine            string            `json:"engine,omitempty"`
	Name              string            `json:"name,omitempty"`
	Format            string            `json:"format,omitempty"`
	OriginalFormat    string            `json:"originalFormat,omitempty"`
	FormatDescription string            `json:"formatDescription,omitempty"`
	MimeType          string            `json:"mimeType,omitempty"`
	Loader            string            `json:"loader,omitempty"`
	Width             int               `json:"width,omitempty"`
	Height            int               `json:"height,omitempty"`
	PageHeight        int               `json:"pageHeight,omitempty"`
	Pages             int               `json:"pages,omitempty"`
	PageDelay         []int             `json:"pageDelay,omitempty"`
	Loop              int               `json:"loop,omitempty"`
	OffsetX           int               `json:"offsetX,omitempty"`
	OffsetY           int               `json:"offsetY,omitempty"`
	Bands             int               `json:"bands,omitempty"`
	BandFormat        string            `json:"bandFormat,omitempty"`
	Depth             int               `json:"depth,omitempty"`
	Colorspace        string            `json:"colorspace,omitempty"`
	Coding            string            `json:"coding,omitempty"`
	ResX              float64           `json:"resX,omitempty"`
	ResY              float64           `json:"resY,omitempty"`
	ResolutionUnit    string            `json:"resolutionUnit,omitempty"`
	Orientation       string            `json:"orientation,omitempty"`
	Compression       string            `json:"compression,omitempty"`
	Quality           float64           `json:"quality,omitempty"`
	Gamma             float64           `json:"gamma,omitempty"`
	HasAlpha          bool              `json:"hasAlpha,omitempty"`
	HasProfile        bool              `json:"hasProfile,omitempty"`
	HasExif           bool              `json:"hasExif,omitempty"`
	HasICCProfile     bool              `json:"hasICCProfile,omitempty"`
	HasIPTC           bool              `json:"hasIPTC,omitempty"`
	HasXMP            bool              `json:"hasXMP,omitempty"`
	ICCProfileSize    int               `json:"iccProfileSize,omitempty"`
	Exif              map[string]string `json:"exif,omitempty"`
	XMP               string            `json:"xmp,omitempty"`
	Frames            []*Geometry       `json:"frames,omitempty"`
	Fields            []string          `json:"fields,omitempty"`
}

// NormalizeExifKey converts backend-specific EXIF keys (ImageMagick "exif:Make",
// libvips "exif-ifd0-Make", "exif-ifd2-DateTimeOriginal") into a unified tag name
// (e.g. "Make", "DateTimeOriginal"). Returns "" for binary blob entries like "exif-data".
func NormalizeExifKey(key string) string {
	k := strings.TrimSpace(key)
	if k == "" || k == "exif-data" {
		return ""
	}
	if rest, ok := strings.CutPrefix(k, "exif:"); ok {
		return strings.TrimSpace(rest)
	}
	if m := reVipsExifKey.FindStringSubmatch(k); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return k
}

// NormalizeExifValue strips the trailing libvips diagnostic suffix
// " (<display>, <type>, <n> components, <m> bytes)" when present.
func NormalizeExifValue(val string) string {
	v := strings.TrimSpace(val)
	if m := reVipsExifValue.FindStringSubmatch(v); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return v
}

// ExifOrientationName maps numeric EXIF orientation codes (1-8) to ImageMagick-style names.
func ExifOrientationName(orientation int) string {
	switch orientation {
	case 1:
		return "TopLeft"
	case 2:
		return "TopRight"
	case 3:
		return "BottomRight"
	case 4:
		return "BottomLeft"
	case 5:
		return "LeftTop"
	case 6:
		return "RightTop"
	case 7:
		return "RightBottom"
	case 8:
		return "LeftBottom"
	default:
		return ""
	}
}

// ExtractExifFromProperties extracts and normalizes "exif:*" entries from ImageMagick properties.
func ExtractExifFromProperties(props map[string]any) map[string]string {
	if len(props) == 0 {
		return nil
	}
	exifData := make(map[string]string)
	for k, v := range props {
		if !strings.HasPrefix(k, "exif:") {
			continue
		}
		normKey := NormalizeExifKey(k)
		if normKey == "" || v == nil {
			continue
		}
		normVal := NormalizeExifValue(fmt.Sprint(v))
		if normVal != "" {
			exifData[normKey] = normVal
		}
	}
	if len(exifData) == 0 {
		return nil
	}
	return exifData
}
