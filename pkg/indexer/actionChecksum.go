package indexer

import (
	"context"
	"io"
	"os"

	"emperror.dev/errors"
	"github.com/je4/utils/v2/pkg/checksum"
)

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

// ActionChecksum computes cryptographic message digests concurrently over input streams.
type ActionChecksum struct {
	name    string
	digests []checksum.DigestAlgorithm
}

// CanHandle returns true as checksum calculation applies to all file types.
func (as *ActionChecksum) CanHandle(_ string, _ string) bool {
	return true
}

// NewActionChecksum creates and registers a new ActionChecksum instance with the dispatcher.
func NewActionChecksum(name string, digests []checksum.DigestAlgorithm, ad *ActionDispatcher) Action {
	as := &ActionChecksum{name: name, digests: digests}
	ad.RegisterAction(as)
	return as
}

func (as *ActionChecksum) GetWeight() uint {
	return 10
}

func (as *ActionChecksum) GetCaps() ActionCapability {
	return ACTSTREAM
}

func (as *ActionChecksum) GetName() string {
	return as.name
}

func (as *ActionChecksum) Stream(ctx context.Context, _ string, reader io.Reader, _ string) (*ResultV2, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cw, err := checksum.NewChecksumWriter(as.digests)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot create checksum writer")
	}
	defer func() {
		_ = cw.Close()
	}()
	if _, err := io.Copy(cw, reader); err != nil {
		return nil, errors.Wrap(err, "cannot copy stream data")
	}
	if err := cw.Close(); err != nil {
		return nil, errors.Wrap(err, "cannot close checksum writer")
	}
	checksums, err := cw.GetChecksums()
	if err != nil {
		return nil, errors.Wrap(err, "cannot get checksums")
	}
	var result = NewResultV2()
	result.Metadata[as.GetName()] = checksums
	for digest, val := range checksums {
		result.Checksum[string(digest)] = val
	}
	return result, nil
}

func (as *ActionChecksum) DoV2(ctx context.Context, filename string) (*ResultV2, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reader, err := os.Open(filename)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot open file '%s'", filename)
	}
	defer func() {
		_ = reader.Close()
	}()
	cw, err := checksum.NewChecksumWriter(as.digests)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot create checksum writer")
	}
	defer func() {
		_ = cw.Close()
	}()
	if _, err := io.Copy(cw, reader); err != nil {
		return nil, errors.Wrap(err, "cannot copy stream data")
	}
	if err := cw.Close(); err != nil {
		return nil, errors.Wrap(err, "cannot close checksum writer")
	}
	checksums, err := cw.GetChecksums()
	if err != nil {
		return nil, errors.Wrap(err, "cannot get checksums")
	}
	var result = NewResultV2()
	result.Metadata[as.GetName()] = checksums
	return result, nil
}

var (
	_ Action = &ActionChecksum{}
)
