// Package util
// Copyright 2021 Juergen Enge, info-age GmbH, Basel. All rights reserved.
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
package util

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"time"

	"emperror.dev/errors"
	"github.com/BurntSushi/toml"
	"github.com/je4/utils/v2/pkg/stashconfig"
	"github.com/je4/utils/v2/pkg/zLogger"
	"github.com/ocfl-archive/indexer/v3/pkg/indexer"
	"github.com/rs/zerolog"
	"go.ub.unibas.ch/config/pkg/types"
)

type Config struct {
	Indexer *indexer.Config
	Log     stashconfig.Config `toml:"log"`
}

// Deprecated: OptimizeConfig is no longer called automatically by InitIndexer.
// Use ext_NNNN_indexer's Autoconfig implementation instead.
func OptimizeConfig(conf *indexer.Config, logger zLogger.ZLogger) (types.MiniConfig, error) {
	miniConfig := types.MiniConfig{}
	if logger == nil {
		l := zerolog.New(zerolog.NewConsoleWriter())
		logger = &l
	}
	if conf.Siegfried.SignatureFile == "" {
		current, err := user.Current()
		if err != nil {
			return nil, errors.Wrap(err, "cannot get current user")
		}
		fp := filepath.Join(current.HomeDir, "siegfried", "default.sig")
		fi, err := os.Stat(fp)
		if err == nil && !fi.IsDir() {
			conf.Siegfried.SignatureFile = fp
		} else {
			conf.Siegfried.SignatureFile = "internal"
		}
		miniConfig["siegfried.signaturefile"] = conf.Siegfried.SignatureFile
	}
	miniConfig["siegfried.enabled"] = conf.Siegfried.Enabled
	if conf.FFMPEG.Enabled {
		if ffprobepath, ok := CheckProgram(CheckProgramFFProbe, conf.FFMPEG.FFProbe); ok {
			conf.FFMPEG.FFProbe = ffprobepath
		} else {
			conf.FFMPEG.Enabled = false
		}
		if !conf.FFMPEG.Enabled {
			logger.Info().Msg("FFMPEG disabled")
		}
		miniConfig["ffmpeg.enabled"] = conf.FFMPEG.Enabled
		miniConfig["ffmpeg.ffprobe"] = conf.FFMPEG.FFProbe
		miniConfig["ffmpeg.enabled"] = conf.FFMPEG.Enabled
	}
	if conf.ImageMagick.Enabled {
		if convertpath, ok := CheckProgram(CheckProgramMagickConvert, conf.ImageMagick.Convert); ok {
			conf.ImageMagick.Convert = convertpath
		} else {
			conf.ImageMagick.Enabled = false
		}
		if identifypath, ok := CheckProgram(CheckProgramMagickIdentify, conf.ImageMagick.Identify); ok {
			conf.ImageMagick.Identify = identifypath
		} else {
			conf.ImageMagick.Enabled = false
		}
		if !conf.ImageMagick.Enabled {
			logger.Info().Msg("ImageMagick disabled")
		}
		miniConfig["imagemagick.enabled"] = conf.ImageMagick.Enabled
		miniConfig["imagemagick.identify"] = conf.ImageMagick.Identify
		miniConfig["imagemagick.convert"] = conf.ImageMagick.Convert
		miniConfig["imagemagick.enabled"] = conf.ImageMagick.Enabled
	}
	if conf.Tika.Enabled {
		tikaoptimize := func() error {
			if conf.Tika.AddressMeta == "" {
				conf.Tika.AddressMeta = "http://localhost:9998/meta"
			}
			baseImage := image.NewRGBA(image.Rect(0, 0, 10, 10))
			imageBuffer := bytes.NewBuffer(nil)
			if err := png.Encode(imageBuffer, baseImage); err != nil {
				return errors.Wrap(err, "png.Encode")
			}
			client := &http.Client{}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second*3)
			defer cancel()
			reader := bytes.NewBuffer(imageBuffer.Bytes())
			req, err := http.NewRequestWithContext(ctx, http.MethodPut, conf.Tika.AddressMeta, reader)
			if err != nil {
				return errors.Wrapf(err, "cannot create tika request - %v", conf.Tika.AddressMeta)
			}
			req.Header.Add("Accept", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				conf.Tika.Enabled = false
				return nil
			}
			defer func() {
				_ = resp.Body.Close()
			}()

			if resp.StatusCode != http.StatusOK {
				conf.Tika.Enabled = false
				return nil
			}
			bodyData, err := io.ReadAll(resp.Body)
			if err != nil {
				return errors.Wrapf(err, "cannot read tika response - %v", conf.Tika.AddressMeta)
			}
			var meta = &struct {
				Width  string
				Height string
			}{}
			if err := json.Unmarshal(bodyData, meta); err != nil {
				conf.Tika.Enabled = false
				return nil
			}
			if meta.Width != "10" || meta.Height != "10" {
				conf.Tika.Enabled = false
				return nil
			}
			return nil
		}
		if err := tikaoptimize(); err != nil {
			return nil, errors.Wrap(err, "tikaoptimize")
		}
		if !conf.Tika.Enabled {
			logger.Info().Msg("Tika disabled")
		}
		miniConfig["tika.enabled"] = conf.Tika.Enabled
		miniConfig["tika.addressmeta"] = conf.Tika.AddressMeta
		miniConfig["tika.enabled"] = conf.Tika.Enabled
	}
	miniConfig["enabled"] = conf.Enabled
	miniConfig["optimize"] = false
	return miniConfig, nil
}

//goland:noinspection GoUnusedExportedFunction
func LoadConfig(tomlBytes []byte) (*Config, error) {
	var conf = &Config{
		Indexer: &indexer.Config{},
		Log: stashconfig.Config{
			Level: "ERROR",
		},
	}

	if err := toml.Unmarshal(tomlBytes, conf); err != nil {
		return nil, errors.Wrapf(err, "Error unmarshalling config")
	}
	return conf, nil
}
