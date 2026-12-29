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
	stdjson "encoding/json"
	"encoding/json/v2"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"emperror.dev/errors"
	ffmpegModels "github.com/je4/goffmpeg/models"
)

var regexFFProbeMime = regexp.MustCompile("^((audio|video)/.*)|(application/mp4)|(application/mpeg)$")

// ActionFFProbe extracts technical audio/video metadata and stream geometry using ffprobe.
type ActionFFProbe struct {
	name    string
	ffprobe string
	wsl     bool
	timeout time.Duration
	caps    ActionCapability
	mime    []FFMPEGMime
}

// CanHandle checks whether ffprobe can handle the provided content type or file extension.
func (as *ActionFFProbe) CanHandle(contentType string, filename string) bool {
	if regexFFProbeMime.MatchString(contentType) {
		return true
	}
	return slices.Contains(
		[]string{
			".3g2", ".3gp", ".amv", ".asf", ".avi", ".drc", ".flv",
			".flv", ".flv", ".f4v", ".f4p", ".f4a", ".f4b", ".gif",
			".gifv", ".m4v", ".mkv", ".mng", ".mov", ".qt", ".mp4",
			".m4v", ".mpg", ".mp2", ".mpeg", ".mpe", ".mpv", ".mpg",
			".mpeg", ".m2v", ".mts", ".m2ts", ".ts", ".mxf", ".nsv",
			".ogv", ".ogg", ".rm", ".rmvb", ".roq", ".svi", ".viv",
			".vob", ".webm", ".wmv", ".yuv", ".3gp", ".aa", ".aac",
			".aax", ".act", ".aiff", ".alac", ".amr", ".ape", ".au",
			".awb", ".dss", ".dvf", ".flac", ".gsm", ".iklax", ".ivs",
			".m4a", ".m4b", ".m4p", ".mmf", ".mp3", ".mpc", ".msv",
			".nmf", ".ogg", ".oga", ".mogg", ".opus", ".ra", ".rm",
			".raw", ".rf64", ".sln", ".tta", ".voc", ".vox", ".wav",
			".wma", ".wv", ".webm", ".8svx", ".cda"},
		strings.ToLower(filepath.Ext(filename)))
}

// NewActionFFProbe creates and registers a new ActionFFProbe instance.
func NewActionFFProbe(name string, ffprobe string, wsl bool, timeout time.Duration, online bool, mime []FFMPEGMime, ad *ActionDispatcher) Action {
	var caps = ACTFILEHEAD | ACTSTREAM
	if online {
		caps |= ACTALLPROTO
	}
	if name == "" {
		name = NameFFProbe
	}
	if timeout == 0 {
		timeout = time.Second * 15
	}
	if caps == 0 {
		caps = ACTFILEHEAD | ACTSTREAM
	}

	af := &ActionFFProbe{name: name, ffprobe: ffprobe, wsl: wsl, timeout: timeout, caps: caps, mime: mime}
	ad.RegisterAction(af)
	return af
}

func (as *ActionFFProbe) GetWeight() uint {
	return 50
}

func (as *ActionFFProbe) GetCaps() ActionCapability {
	return as.caps
}

func (as *ActionFFProbe) GetName() string {
	return as.name
}

var audioOnlyExtensions = []string{
	".3gp", ".aa", ".aac", ".aax", ".act", ".aiff", ".alac", ".amr", ".ape", ".au",
	".awb", ".dss", ".dvf", ".flac", ".gsm", ".iklax", ".ivs",
	".m4a", ".m4b", ".m4p", ".mmf", ".mp3", ".mpc", ".msv",
	".nmf", ".ogg", ".oga", ".mogg", ".opus", ".ra",
	".raw", ".rf64", ".sln", ".tta", ".voc", ".vox", ".wav",
	".wma", ".wv", ".8svx", ".cda",
}

func isAudioStream(contentType string, filename string) bool {
	if strings.HasPrefix(strings.ToLower(contentType), "audio/") {
		return true
	}
	return slices.Contains(audioOnlyExtensions, strings.ToLower(filepath.Ext(filename)))
}

type ffprobeStreamMeta struct {
	Streams []struct {
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
}

func (as *ActionFFProbe) buildResult(metadata ffmpegModels.Metadata, streamMeta ffprobeStreamMeta, packetMaxEnd float64) *ResultV2 {
	// calculate duration and dimension
	var result = NewResultV2()
	d, _ := strconv.ParseFloat(metadata.Format.Duration, 64)
	if d <= 0 {
		for _, stream := range metadata.Streams {
			if sd, err := strconv.ParseFloat(stream.Duration, 64); err == nil && sd > d {
				d = sd
			}
		}
	}
	if d <= 0 && packetMaxEnd > 0 {
		d = packetMaxEnd
	}
	result.Duration = uint(d) // time.Duration(d * float64(time.Second))
	var hasAudio, hasVideo bool
	for i, stream := range metadata.Streams {
		isAttachedPic := i < len(streamMeta.Streams) && streamMeta.Streams[i].Disposition.AttachedPic != 0
		if !isAttachedPic && (stream.Width > 0 || stream.Height > 0) {
			result.Width = uint(stream.Width)
			result.Height = uint(stream.Height)
		}
		if stream.CodecType == "audio" {
			hasAudio = true
		}
		if stream.CodecType == "video" && !isAttachedPic {
			hasVideo = true
		}
	}

	for _, m := range as.mime {
		if m.Audio == hasAudio && m.Video == hasVideo && m.Format == metadata.Format.FormatName {
			result.Mimetypes = append(result.Mimetypes, m.Mime)
		}
	}
	result.Metadata[as.GetName()] = metadata
	if hasVideo {
		result.Type = "video"
	} else if hasAudio {
		result.Type = "audio"
	}
	result.Subtype = metadata.Format.FormatName
	return result
}

func (as *ActionFFProbe) parseFFProbeOutput(data []byte) (*ResultV2, error) {
	var metadata ffmpegModels.Metadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return nil, errors.Wrapf(err, "cannot unmarshall metadata: %s", string(data))
	}
	var streamMeta ffprobeStreamMeta
	_ = json.Unmarshal(data, &streamMeta)
	return as.buildResult(metadata, streamMeta, 0), nil
}

// parseFFProbeStream parses ffprobe JSON output in streaming fashion so that
// packet timestamps can be scanned in O(1) memory without buffering all packets.
func (as *ActionFFProbe) parseFFProbeStream(r io.Reader) (*ResultV2, error) {
	dec := stdjson.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return nil, errors.Wrap(err, "cannot read ffprobe JSON output")
	}
	delim, ok := tok.(stdjson.Delim)
	if !ok || delim != '{' {
		return nil, errors.Errorf("unexpected ffprobe JSON start token: %v", tok)
	}

	var metadata ffmpegModels.Metadata
	var streamMeta ffprobeStreamMeta
	var packetMaxEnd float64

	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, errors.Wrap(err, "cannot read ffprobe JSON key")
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, errors.Errorf("unexpected ffprobe JSON key token: %v", keyTok)
		}
		switch key {
		case "packets":
			arrStart, err := dec.Token()
			if err != nil {
				return nil, errors.Wrap(err, "cannot read ffprobe packets array")
			}
			if d, ok := arrStart.(stdjson.Delim); !ok || d != '[' {
				return nil, errors.Errorf("unexpected ffprobe packets token: %v", arrStart)
			}
			for dec.More() {
				var pkt struct {
					PTSTime      string `json:"pts_time"`
					DurationTime string `json:"duration_time"`
				}
				if err := dec.Decode(&pkt); err != nil {
					return nil, errors.Wrap(err, "cannot decode ffprobe packet")
				}
				pts, err1 := strconv.ParseFloat(pkt.PTSTime, 64)
				if err1 != nil {
					continue
				}
				dur, _ := strconv.ParseFloat(pkt.DurationTime, 64)
				if end := pts + dur; end > packetMaxEnd {
					packetMaxEnd = end
				}
			}
			if _, err := dec.Token(); err != nil {
				return nil, errors.Wrap(err, "cannot close ffprobe packets array")
			}
		case "streams":
			var raw stdjson.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return nil, errors.Wrap(err, "cannot decode ffprobe streams")
			}
			if err := json.Unmarshal(raw, &metadata.Streams); err != nil {
				return nil, errors.Wrapf(err, "cannot unmarshall ffprobe streams: %s", string(raw))
			}
			wrapped := append(append([]byte(`{"streams":`), raw...), '}')
			_ = json.Unmarshal(wrapped, &streamMeta)
		case "format":
			var raw stdjson.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return nil, errors.Wrap(err, "cannot decode ffprobe format")
			}
			if err := json.Unmarshal(raw, &metadata.Format); err != nil {
				return nil, errors.Wrapf(err, "cannot unmarshall ffprobe format: %s", string(raw))
			}
		default:
			var discard stdjson.RawMessage
			if err := dec.Decode(&discard); err != nil {
				return nil, errors.Wrapf(err, "cannot skip ffprobe field %q", key)
			}
		}
	}

	return as.buildResult(metadata, streamMeta, packetMaxEnd), nil
}

func (as *ActionFFProbe) Stream(ctx context.Context, contentType string, reader io.Reader, filename string) (*ResultV2, error) {
	if !as.CanHandle(contentType, filename) {
		return nil, nil
	}
	if slices.Contains([]string{"image", "pdf"}, contentType) {
		return nil, nil
	}

	cmdparam := []string{"-i", "-", "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", "-show_error"}
	usePacketScan := isAudioStream(contentType, filename)
	if usePacketScan {
		cmdparam = append(cmdparam, "-show_entries", "packet=pts_time,duration_time")
	}
	cmdfile := as.ffprobe
	if as.wsl {
		cmdparam = append([]string{cmdfile}, cmdparam...)
		cmdfile = "wsl"
	}

	cmdCtx, cancel := context.WithTimeout(ctx, as.timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, cmdfile, cmdparam...)
	cmd.Stdin = reader

	if usePacketScan {
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return nil, errors.Wrapf(err, "cannot open stdout pipe for (%s %s) for file '%s'", cmdfile, cmdparam, filename)
		}
		if err := cmd.Start(); err != nil {
			return nil, errors.Wrapf(err, "error starting (%s %s) for file '%s'", cmdfile, cmdparam, filename)
		}
		result, parseErr := as.parseFFProbeStream(stdout)
		_, _ = io.Copy(io.Discard, stdout)
		waitErr := cmd.Wait()
		if waitErr != nil {
			return nil, errors.Wrapf(waitErr, "error executing (%s %s) for file '%s'", cmdfile, cmdparam, filename)
		}
		if parseErr != nil {
			return nil, parseErr
		}
		return result, nil
	}

	var out bytes.Buffer
	out.Grow(1024 * 1024) // 1MB size
	cmd.Stdout = &out

	if err := cmd.Run(); err != nil {
		return nil, errors.Wrapf(err, "error executing (%s %s) for file '%s': %v", cmdfile, cmdparam, filename, out.String())
	}

	return as.parseFFProbeOutput(out.Bytes())
}

func (as *ActionFFProbe) DoV2(ctx context.Context, filename string) (*ResultV2, error) {
	cmdparam := []string{"-i", filename, "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", "-show_error"}
	cmdfile := as.ffprobe
	if as.wsl {
		cmdparam = append([]string{cmdfile}, cmdparam...)
		cmdfile = "wsl"
	}

	var out bytes.Buffer
	out.Grow(1024 * 1024) // 1MB size
	cmdCtx, cancel := context.WithTimeout(ctx, as.timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, cmdfile, cmdparam...)
	cmd.Stdout = &out

	if err := cmd.Run(); err != nil {
		return nil, errors.Wrapf(err, "error executing (%s %s) for file '%s': %v", cmdfile, cmdparam, filename, out.String())
	}

	return as.parseFFProbeOutput(out.Bytes())
}

var (
	_ Action = &ActionFFProbe{}
)
