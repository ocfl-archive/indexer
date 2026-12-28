//go:build cgo && govips

// Copyright 2024 Juergen Enge, info-age GmbH, Basel. All rights reserved.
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

package govips

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"emperror.dev/errors"
	"github.com/davidbyttow/govips/v2/vips"
	indexer "github.com/ocfl-archive/indexer/v3/pkg/indexer"
)

var (
	regexIdentifyMime = regexp.MustCompile("^image/")
	vipsStartupOnce   sync.Once
	vipsStartupErr    error
)

func ensureVipsStarted() error {
	vipsStartupOnce.Do(func() {
		vipsStartupErr = vips.Startup(&vips.Config{
			ConcurrencyLevel: 1,
		})
	})
	if vipsStartupErr != nil {
		return errors.Wrap(vipsStartupErr, "govips failed to start libvips")
	}
	return nil
}

func (ai *ActionIdentifyGoVips) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if ai.timeout > 0 {
		return context.WithTimeout(ctx, ai.timeout)
	}
	return ctx, func() {}
}

// IdentifyMetadata is an alias for the shared indexer.IdentifyMetadata struct.
type IdentifyMetadata = indexer.IdentifyMetadata

// ActionIdentifyGoVips extracts image metadata in-process using libvips via govips.
type ActionIdentifyGoVips struct {
	name         string
	timeout      time.Duration
	caps         ActionCapability
	mimeMap      map[string]string
	extensionMap map[*regexp.Regexp]string
}

// NewActionIdentifyGoVips creates and registers a govips-backed identify action.
func NewActionIdentifyGoVips(name, _ string, _ string, _ bool, timeout time.Duration, online bool, ad *ActionDispatcher) Action {
	caps := ACTFILEHEAD
	if online {
		caps |= ACTALLPROTO
	}
	mimeMap, extensionMap := indexer.BuildMagickMimeMaps()
	ai := &ActionIdentifyGoVips{
		name:         name,
		timeout:      timeout,
		caps:         caps,
		mimeMap:      mimeMap,
		extensionMap: extensionMap,
	}
	if ad != nil {
		ad.RegisterAction(ai)
	}
	return ai
}

// CanHandle determines whether govips can process the given MIME type or file extension.
func (ai *ActionIdentifyGoVips) CanHandle(contentType string, filename string) bool {
	if regexIdentifyMime.MatchString(contentType) {
		return true
	}
	for re := range ai.extensionMap {
		if re.MatchString(filename) {
			return true
		}
	}
	return false
}

func (ai *ActionIdentifyGoVips) GetWeight() uint {
	return 50
}

func (ai *ActionIdentifyGoVips) GetCaps() ActionCapability {
	return ACTFILEHEAD | ACTSTREAM
}

func (ai *ActionIdentifyGoVips) GetName() string {
	return ai.name
}

func (ai *ActionIdentifyGoVips) Stream(ctx context.Context, contentType string, reader io.Reader, filename string) (*ResultV2, error) {
	if slices.Contains([]string{"audio", "video", "pdf"}, contentType) {
		return nil, nil
	}
	ctx, cancel := ai.withTimeout(ctx)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot read image stream for '%s'", filename)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := ensureVipsStarted(); err != nil {
		return nil, err
	}
	img, err := vips.NewImageFromBuffer(data)
	if err != nil {
		return nil, errors.Wrapf(err, "govips failed to load image stream '%s'", filename)
	}
	defer img.Close()

	return buildResultFromVips(img, ai.GetName(), filename, true)
}

func (ai *ActionIdentifyGoVips) DoV2(ctx context.Context, filename string) (*ResultV2, error) {
	ctx, cancel := ai.withTimeout(ctx)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := ensureVipsStarted(); err != nil {
		return nil, err
	}
	img, err := vips.NewImageFromFile(filename)
	if err != nil {
		return nil, errors.Wrapf(err, "govips failed to load image file '%s'", filename)
	}
	defer img.Close()

	return buildResultFromVips(img, ai.GetName(), filename, false)
}

func vipsFormatInfo(imgType vips.ImageType) (string, string) {
	switch imgType {
	case vips.ImageTypeAVIF:
		return "AVIF", "image/avif"
	case vips.ImageTypeBMP:
		return "BMP", "image/bmp"
	case vips.ImageTypeGIF:
		return "GIF", "image/gif"
	case vips.ImageTypeHEIF:
		return "HEIF", "image/heif"
	case vips.ImageTypeJP2K:
		return "JP2K", "image/jp2"
	case vips.ImageTypeJPEG:
		return "JPEG", "image/jpeg"
	case vips.ImageTypeJXL:
		return "JXL", "image/jxl"
	case vips.ImageTypePDF:
		return "PDF", "application/pdf"
	case vips.ImageTypePNG:
		return "PNG", "image/png"
	case vips.ImageTypePSD:
		return "PSD", "image/vnd.adobe.photoshop"
	case vips.ImageTypeSVG:
		return "SVG", "image/svg+xml"
	case vips.ImageTypeTIFF:
		return "TIFF", "image/tiff"
	case vips.ImageTypeWEBP:
		return "WEBP", "image/webp"
	default:
		if name, ok := vips.ImageTypes[imgType]; ok && name != "" {
			return strings.ToUpper(name), ""
		}
		return "", ""
	}
}

func vipsBandFormatName(f vips.BandFormat) string {
	switch f {
	case vips.BandFormatNotSet:
		return "notset"
	case vips.BandFormatUchar:
		return "uchar"
	case vips.BandFormatChar:
		return "char"
	case vips.BandFormatUshort:
		return "ushort"
	case vips.BandFormatShort:
		return "short"
	case vips.BandFormatUint:
		return "uint"
	case vips.BandFormatInt:
		return "int"
	case vips.BandFormatFloat:
		return "float"
	case vips.BandFormatComplex:
		return "complex"
	case vips.BandFormatDouble:
		return "double"
	case vips.BandFormatDpComplex:
		return "dpcomplex"
	default:
		return fmt.Sprintf("%d", f)
	}
}

func vipsColorSpaceName(cs vips.Interpretation) string {
	switch cs {
	case vips.InterpretationError:
		return "error"
	case vips.InterpretationMultiband:
		return "multiband"
	case vips.InterpretationBW:
		return "b-w"
	case vips.InterpretationHistogram:
		return "histogram"
	case vips.InterpretationXYZ:
		return "xyz"
	case vips.InterpretationLAB:
		return "lab"
	case vips.InterpretationCMYK:
		return "cmyk"
	case vips.InterpretationLABQ:
		return "labq"
	case vips.InterpretationRGB:
		return "rgb"
	case vips.InterpretationRGB16:
		return "rgb16"
	case vips.InterpretationCMC:
		return "cmc"
	case vips.InterpretationLCH:
		return "lch"
	case vips.InterpretationLABS:
		return "labs"
	case vips.InterpretationSRGB:
		return "srgb"
	case vips.InterpretationYXY:
		return "yxy"
	case vips.InterpretationFourier:
		return "fourier"
	case vips.InterpretationGrey16:
		return "grey16"
	case vips.InterpretationMatrix:
		return "matrix"
	case vips.InterpretationScRGB:
		return "scrgb"
	case vips.InterpretationHSV:
		return "hsv"
	default:
		return fmt.Sprintf("%d", cs)
	}
}

func vipsCodingName(c vips.Coding) string {
	switch c {
	case vips.CodingError:
		return "error"
	case vips.CodingNone:
		return "none"
	case vips.CodingLABQ:
		return "labq"
	case vips.CodingRAD:
		return "rad"
	default:
		return fmt.Sprintf("%d", c)
	}
}

func extractVipsExif(img *vips.ImageRef, fields []string) map[string]string {
	exifData := make(map[string]string)
	for _, field := range fields {
		if !strings.HasPrefix(field, "exif-") || field == "exif-data" {
			continue
		}
		normKey := indexer.NormalizeExifKey(field)
		if normKey == "" {
			continue
		}
		val := img.GetString(field)
		if val == "" {
			val = img.GetAsString(field)
		}
		val = indexer.NormalizeExifValue(val)
		if val != "" {
			exifData[normKey] = val
		}
	}
	if len(exifData) == 0 {
		return nil
	}
	return exifData
}

func buildResultFromVips(img *vips.ImageRef, actionName, filename string, setType bool) (*ResultV2, error) {
	if img == nil {
		return nil, errors.New("nil govips image reference")
	}

	origType := img.OriginalFormat()
	curType := img.Format()
	effectiveType := origType
	if effectiveType == vips.ImageTypeUnknown {
		effectiveType = curType
	}

	format, mimeType := vipsFormatInfo(effectiveType)
	origFormat, _ := vipsFormatInfo(origType)

	width := img.Width()
	height := img.Height()
	pages := img.Pages()
	pageHeight := img.PageHeight()

	fields := img.GetFields()
	slices.Sort(fields)
	hasXMP := slices.Contains(fields, "xmp-data")

	var xmp string
	if hasXMP {
		if raw := img.GetBlob("xmp-data"); len(raw) > 0 {
			xmp = strings.TrimSpace(strings.TrimRight(string(raw), "\x00"))
		}
	}

	hasICC := img.HasICCProfile()
	var iccSize int
	if hasICC {
		iccSize = len(img.GetICCProfile())
	}

	var pageDelay []int
	if pages > 1 {
		if delays, err := img.PageDelay(); err == nil && len(delays) > 0 {
			pageDelay = delays
		}
	}

	meta := IdentifyMetadata{
		Engine:         "govips",
		Name:           filename,
		Format:         format,
		OriginalFormat: origFormat,
		MimeType:       mimeType,
		Loader:         img.GetString("vips-loader"),
		Width:          width,
		Height:         height,
		PageHeight:     pageHeight,
		Pages:          pages,
		PageDelay:      pageDelay,
		Loop:           img.Loop(),
		Bands:          img.Bands(),
		BandFormat:     vipsBandFormatName(img.BandFormat()),
		Colorspace:     vipsColorSpaceName(img.ColorSpace()),
		Coding:         vipsCodingName(img.Coding()),
		ResX:           img.ResX(),
		ResY:           img.ResY(),
		ResolutionUnit: img.GetString("resolution-unit"),
		OffsetX:        img.OffsetX(),
		OffsetY:        img.OffsetY(),
		Orientation:    indexer.ExifOrientationName(img.Orientation()),
		HasAlpha:       img.HasAlpha(),
		HasProfile:     img.HasProfile(),
		HasExif:        img.HasExif(),
		HasICCProfile:  hasICC,
		HasIPTC:        img.HasIPTC(),
		HasXMP:         hasXMP,
		ICCProfileSize: iccSize,
		Exif:           extractVipsExif(img, fields),
		XMP:            xmp,
		Fields:         fields,
	}

	result := NewResultV2()
	if width > 0 {
		result.Width = uint(width)
	}
	frameHeight := height
	if pages > 1 && pageHeight > 0 {
		frameHeight = pageHeight
	}
	if frameHeight > 0 {
		result.Height = uint(frameHeight)
	}
	if mimeType != "" {
		result.Mimetypes = []string{mimeType}
	}
	result.Metadata[actionName] = meta
	if setType {
		result.Type = "image"
		result.Subtype = format
		if result.Subtype == "PDF" {
			result.Type = "text"
		}
	}

	return result, nil
}

func init() {
	err := indexer.RegisterImageMagickActionProvider(indexer.ImageMagickActionProvider{
		New: NewActionIdentifyGoVips,
	})
	if err != nil {
		panic(err)
	}
}

var (
	_ Action = (*ActionIdentifyGoVips)(nil)
)
