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
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"

	"emperror.dev/errors"
)

// java -jar tika-server-1.24.jar -enableUnsecureFeatures -enableFileUrl --port=9997

// ActionTika executes HTTP requests to an Apache Tika server for metadata or full-text extraction.
type ActionTika struct {
	name          string
	url           string
	timeout       time.Duration
	regexpMime    *regexp.Regexp
	regexpMimeNot *regexp.Regexp
	caps          ActionCapability
	field         string
}

// CanHandle checks if the content type matches the include/exclude regex filters.
func (at *ActionTika) CanHandle(contentType string, _ string) bool {
	if at.regexpMime != nil && !at.regexpMime.MatchString(contentType) {
		return false
	}
	if at.regexpMimeNot != nil && at.regexpMimeNot.MatchString(contentType) {
		return false
	}
	return true
}

// NewActionTika creates and registers a new ActionTika instance.
func NewActionTika(name, uri string, timeout time.Duration, regexpMime, regexpMimeNot, field string, online bool, ad *ActionDispatcher) Action {
	var caps = ACTFILEHEAD
	if online {
		caps |= ACTALLPROTO
	}
	at := &ActionTika{
		name:    name,
		url:     uri,
		timeout: timeout,
		caps:    caps,
		field:   field,
	}
	if regexpMime != "" {
		at.regexpMime = regexp.MustCompile(regexpMime)
	}
	if regexpMimeNot != "" {
		at.regexpMimeNot = regexp.MustCompile(regexpMimeNot)
	}
	ad.RegisterAction(at)
	return at
}

func (at *ActionTika) GetWeight() uint {
	return 50
}

func (at *ActionTika) GetCaps() ActionCapability {
	return ACTFILEHEAD | ACTSTREAM
}

func (at *ActionTika) GetName() string {
	return at.name
}

func (at *ActionTika) Stream(ctx context.Context, contentType string, reader io.Reader, filename string) (*ResultV2, error) {
	if !at.CanHandle(contentType, filename) {
		return nil, nil
	}
	client := &http.Client{}
	reqCtx, cancel := context.WithTimeout(ctx, at.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPut, at.url, reader)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot create tika request - %v", at.url)
	}
	req.Header.Add("Accept", "application/json")
	req.Header.Add("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	//req.Header.Add("fileUrl", uri.String())
	tresp, err := client.Do(req)
	if err != nil {
		return nil, errors.Wrapf(err, "error in tika request - %v", at.url)
	}
	defer func() {
		_ = tresp.Body.Close()
	}()
	bodyBytes, err := io.ReadAll(tresp.Body)
	if err != nil {
		return nil, errors.Wrapf(err, "error reading body - %v", at.url)
	}

	if tresp.StatusCode != http.StatusOK {
		return nil, errors.New(fmt.Sprintf("status not ok - %v -> %v: %s", at.url, tresp.Status, string(bodyBytes)))
	}

	if bodyBytes[0] == '{' {
		bodyBytes = append([]byte{'['}, bodyBytes...)
		bodyBytes = append(bodyBytes, ']')
	}
	meta := make([]map[string]interface{}, 0)
	err = json.Unmarshal(bodyBytes, &meta)
	if err != nil {
		return nil, errors.Wrapf(err, "error decoding json - %v", string(bodyBytes))
	}
	var result = NewResultV2()
	if at.field != "" {
		if len(meta) > 0 {
			fls, ok := meta[0][at.field]
			if ok {
				result.Metadata[at.GetName()] = fls
			}
		}
	} else {
		result.Metadata[at.GetName()] = meta
	}

	if len(meta) > 0 {
		if mtype, ok := meta[0]["Content-Type"]; ok {
			if mTypeString, ok := mtype.(string); ok {
				result.Mimetypes = append(result.Mimetypes, mTypeString)
			}
		}
		if durationAny, ok := meta[0]["xmpDM:duration"]; ok {
			if durationStr, ok := durationAny.(string); ok {
				if durationFloat, err := strconv.ParseFloat(durationStr, 64); err == nil {
					result.Duration = uint(math.Floor(durationFloat))
				}
			}
		}
	}
	return result, nil
}

func (at *ActionTika) DoV2(ctx context.Context, filename string) (*ResultV2, error) {
	reader, err := os.Open(filename)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot open file '%s'", filename)
	}
	defer func() {
		_ = reader.Close()
	}()
	client := &http.Client{}
	reqCtx, cancel := context.WithTimeout(ctx, at.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPut, at.url, reader)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot create tika request - %v", at.url)
	}
	req.Header.Add("Accept", "application/json")
	req.Header.Add("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	//req.Header.Add("fileUrl", uri.String())
	tresp, err := client.Do(req)
	if err != nil {
		return nil, errors.Wrapf(err, "error in tika request - %v", at.url)
	}
	defer func() {
		_ = tresp.Body.Close()
	}()
	bodyBytes, err := io.ReadAll(tresp.Body)
	if err != nil {
		return nil, errors.Wrapf(err, "error reading body - %v", at.url)
	}

	if tresp.StatusCode != http.StatusOK {
		return nil, errors.New(fmt.Sprintf("status not ok - %v -> %v: %s", at.url, tresp.Status, string(bodyBytes)))
	}

	if bodyBytes[0] == '{' {
		bodyBytes = append([]byte{'['}, bodyBytes...)
		bodyBytes = append(bodyBytes, ']')
	}
	meta := make([]map[string]interface{}, 0)
	err = json.Unmarshal(bodyBytes, &meta)
	if err != nil {
		return nil, errors.Wrapf(err, "error decoding json - %v", string(bodyBytes))
	}
	var result = NewResultV2()
	if at.field != "" {
		if len(meta) > 0 {
			fls, ok := meta[0][at.field]
			if ok {
				result.Metadata[at.GetName()] = fls
			}
		}
	} else {
		result.Metadata[at.GetName()] = meta
	}

	if len(meta) > 0 {
		if mtype, ok := meta[0]["Content-Type"]; ok {
			if mTypeString, ok := mtype.(string); ok {
				result.Mimetypes = append(result.Mimetypes, mTypeString)
			}
		}
	}
	return result, nil
}

var (
	_ Action = (*ActionTika)(nil)
)
