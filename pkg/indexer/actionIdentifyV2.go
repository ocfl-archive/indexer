// Package indexer
// Copyright 2020 Juergen Enge, info-age GmbH, Basel. All rights reserved.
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
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"emperror.dev/errors"
)

var regexIdentifyMime = regexp.MustCompile("^image/")

// ImageMagickActionProvider contains the optional in-process image identification
// constructor supplied by an optional module (such as github.com/ocfl-archive/indexer/v3/govips).
type ImageMagickActionProvider struct {
	New func(name, identify, convert string, wsl bool, timeout time.Duration, online bool, ad *ActionDispatcher) Action
}

var (
	imageMagickProviderMu sync.RWMutex
	imageMagickProvider   *ImageMagickActionProvider
)

// RegisterImageMagickActionProvider registers an optional in-process provider that replaces
// the default ImageMagick CLI implementation when NewActionIdentifyV2 is called.
func RegisterImageMagickActionProvider(provider ImageMagickActionProvider) error {
	if provider.New == nil {
		return errors.New("incomplete imagemagick action provider")
	}

	imageMagickProviderMu.Lock()
	defer imageMagickProviderMu.Unlock()
	if imageMagickProvider != nil {
		return errors.New("imagemagick action provider already registered")
	}
	imageMagickProvider = &provider
	return nil
}

func registeredImageMagickActionProvider() *ImageMagickActionProvider {
	imageMagickProviderMu.RLock()
	defer imageMagickProviderMu.RUnlock()
	return imageMagickProvider
}

// BuildMagickMimeMaps builds MIME and filename-extension lookup maps from the embedded ImageMagick mime.xml.
func BuildMagickMimeMaps() (map[string]string, map[*regexp.Regexp]string) {
	mimeMap := map[string]string{}
	extensionMap := map[*regexp.Regexp]string{}
	if mime, err := GetMagickMime(); err == nil && mime != nil {
		for _, m := range mime {
			var pattern, acronym string
			if m.Pattern != nil {
				pattern = *m.Pattern
			}
			if m.Acronym != nil {
				acronym = *m.Acronym
			}
			if pattern != "" {
				extensionMap[regexp.MustCompile(wildCardToRegexp(pattern))] = acronym
			}
			if acronym != "" {
				mimeMap[m.Type] = acronym
			} else {
				m.Type = strings.ToLower(m.Type)
				if strings.HasPrefix(m.Type, "image/") {
					t := m.Type[6:]
					if t != "" && !strings.ContainsAny(t, ".-") {
						mimeMap[m.Type] = t
					}
				}
			}
		}
	}
	return mimeMap, extensionMap
}

// ParseMagickJSON parses ImageMagick JSON output into a ResultV2 containing an IdentifyMetadata entry.
func ParseMagickJSON(data []byte, actionName, filename string, setType bool) (*ResultV2, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("no metadata from imagemagick found")
	}
	if trimmed[0] == '{' {
		buf := make([]byte, 0, len(trimmed)+2)
		buf = append(buf, '[')
		buf = append(buf, trimmed...)
		buf = append(buf, ']')
		trimmed = buf
	}

	var meta []*MagickResult
	if err := json.Unmarshal(trimmed, &meta); err != nil {
		return nil, errors.Wrapf(err, "cannot unmarshall metadata: %s", string(trimmed))
	}
	if len(meta) == 0 {
		return nil, errors.New("no metadata from imagemagick found")
	}

	var frames []*Geometry
	result := NewResultV2()
	var mimetypes []string
	for _, m := range meta {
		if m == nil || m.Image == nil {
			continue
		}
		if m.Image.MimeType != "" {
			mimetypes = append(mimetypes, m.Image.MimeType)
		}
		if m.Image.Geometry != nil {
			frames = append(frames, m.Image.Geometry)
			if uint(m.Image.Geometry.Width+m.Image.Geometry.X) > result.Width {
				result.Width = uint(m.Image.Geometry.Width + m.Image.Geometry.X)
			}
			if uint(m.Image.Geometry.Height+m.Image.Geometry.Y) > result.Height {
				result.Height = uint(m.Image.Geometry.Height + m.Image.Geometry.Y)
			}
		}
	}

	metadata := IdentifyMetadata{
		Engine: "imagemagick",
		Name:   filename,
		Pages:  len(frames),
		Frames: frames,
	}
	if first := meta[0]; first != nil && first.Image != nil {
		img := first.Image
		metadata.Format = img.Format
		metadata.FormatDescription = img.FormatDescription
		metadata.MimeType = img.MimeType
		metadata.Loop = img.Iterations
		metadata.Depth = img.Depth
		metadata.Colorspace = img.Colorspace
		metadata.ResolutionUnit = img.Units
		if metadata.ResolutionUnit == "Undefined" {
			metadata.ResolutionUnit = ""
		}
		metadata.Orientation = img.Orientation
		metadata.Compression = img.Compression
		metadata.Quality = float64(img.Quality)
		metadata.Gamma = float64(img.Gamma)
		if img.Geometry != nil {
			metadata.Width = int(img.Geometry.Width)
			metadata.Height = int(img.Geometry.Height)
			metadata.OffsetX = int(img.Geometry.X)
			metadata.OffsetY = int(img.Geometry.Y)
		}
		if img.Resolution != nil {
			metadata.ResX = float64(img.Resolution.X)
			metadata.ResY = float64(img.Resolution.Y)
		}
		if img.PageGeometry != nil {
			metadata.PageHeight = int(img.PageGeometry.Height)
		}
		if img.ChannelDepth != nil {
			if _, ok := img.ChannelDepth["alpha"]; ok {
				metadata.HasAlpha = true
			}
		}
		if len(img.Profiles) > 0 {
			metadata.HasProfile = true
			if _, ok := img.Profiles["exif"]; ok {
				metadata.HasExif = true
			}
			if iccRaw, ok := img.Profiles["icc"]; ok {
				metadata.HasICCProfile = true
				if iccMap, ok := iccRaw.(map[string]any); ok {
					if l, ok := iccMap["length"].(float64); ok {
						metadata.ICCProfileSize = int(l)
					}
				}
			}
			if _, ok := img.Profiles["iptc"]; ok {
				metadata.HasIPTC = true
			}
			if _, ok := img.Profiles["xmp"]; ok {
				metadata.HasXMP = true
			}
		}
		if exif := ExtractExifFromProperties(img.Properties); len(exif) > 0 {
			metadata.Exif = exif
			metadata.HasExif = true
		}
	}

	slices.Sort(mimetypes)
	result.Mimetypes = slices.Compact(mimetypes)
	result.Metadata[actionName] = metadata
	if setType {
		result.Type = "image"
		result.Subtype = metadata.Format
		if result.Subtype == "PDF" {
			result.Type = "text"
		}
	}

	return result, nil
}

// ActionIdentifyV2 extracts image geometry, color depth, format profiles, and frame details using ImageMagick.
type ActionIdentifyV2 struct {
	name         string
	identify     string
	convert      string
	wsl          bool
	timeout      time.Duration
	caps         ActionCapability
	mimeMap      map[string]string
	extensionMap map[*regexp.Regexp]string
}

// CanHandle determines whether ImageMagick can process the given MIME type or file extension.
func (ai *ActionIdentifyV2) CanHandle(contentType string, filename string) bool {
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

// NewActionIdentifyV2 creates and registers an ActionIdentifyV2 instance.
// If an optional provider has been registered (e.g. via the govips module with CGO and build tag 'govips'),
// that in-process implementation is used; otherwise the ImageMagick CLI implementation is returned.
func NewActionIdentifyV2(name, identify, convert string, wsl bool, timeout time.Duration, online bool, ad *ActionDispatcher) Action {
	if provider := registeredImageMagickActionProvider(); provider != nil {
		return provider.New(name, identify, convert, wsl, timeout, online, ad)
	}
	var caps = ACTFILEHEAD
	if online {
		caps |= ACTALLPROTO
	}
	mimeMap, extensionMap := BuildMagickMimeMaps()
	ai := &ActionIdentifyV2{
		name:         name,
		identify:     identify,
		convert:      convert,
		wsl:          wsl,
		timeout:      timeout,
		caps:         caps,
		mimeMap:      mimeMap,
		extensionMap: extensionMap,
	}
	ad.RegisterAction(ai)
	return ai
}

func (ai *ActionIdentifyV2) GetWeight() uint {
	return 50
}

func (ai *ActionIdentifyV2) GetCaps() ActionCapability {
	return ACTFILEHEAD | ACTSTREAM
}

func (ai *ActionIdentifyV2) GetName() string {
	return ai.name
}

func (ai *ActionIdentifyV2) Stream(ctx context.Context, contentType string, reader io.Reader, filename string) (*ResultV2, error) {
	if slices.Contains([]string{"audio", "video", "pdf"}, contentType) {
		return nil, nil
	}
	infile := "-"
	for re, t := range ai.extensionMap {
		if re.MatchString(filename) {
			if t != "" {
				infile = t + ":-"
			}
			break
		}
	}

	var cmdParts []string
	if ai.wsl {
		cmdParts = append(cmdParts, "wsl")
	}
	cmdParts = append(cmdParts, strings.Split(ai.convert, " ")...)
	cmdParts = append(cmdParts, infile, "json:-")

	var out bytes.Buffer
	out.Grow(1024 * 1024) // 1MB size
	cmdCtx, cancel := context.WithTimeout(ctx, ai.timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, cmdParts[0], cmdParts[1:]...)
	cmd.Stdin = reader
	cmd.Stdout = &out

	if err := cmd.Run(); err != nil {
		return nil, errors.Wrapf(err, "error executing (%s) for file '%s': %v", strings.Join(cmdParts, " "), filename, out.String())
	}

	return ParseMagickJSON(out.Bytes(), ai.GetName(), filename, true)
}

func (ai *ActionIdentifyV2) DoV2(ctx context.Context, filename string) (*ResultV2, error) {
	infile := filename
	for re, t := range ai.extensionMap {
		if re.MatchString(filename) {
			infile = t + ":" + filename
			break
		}
	}
	cmdparam := []string{infile, "json:-"}
	cmdfile := ai.convert
	if ai.wsl {
		cmdparam = append([]string{cmdfile}, cmdparam...)
		cmdfile = "wsl"
	}

	var out bytes.Buffer
	out.Grow(1024 * 1024) // 1MB size
	cmdCtx, cancel := context.WithTimeout(ctx, ai.timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, cmdfile, cmdparam...)
	cmd.Stdout = &out

	if err := cmd.Run(); err != nil {
		return nil, errors.Wrapf(err, "error executing (%s %s) for file '%s': %v", cmdfile, cmdparam, filename, out.String())
	}

	return ParseMagickJSON(out.Bytes(), ai.GetName(), filename, false)
}

var (
	_ Action = (*ActionIdentifyV2)(nil)
)
