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

package indexer

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// YaraXMatchInfo contains detailed offset and length information for pattern matches.
type YaraXMatchInfo struct {
	Offset uint64 `json:"offset"`
	Length uint64 `json:"length"`
}

// YaraXPatternInfo contains matched patterns and their match spans for a rule.
type YaraXPatternInfo struct {
	Identifier string           `json:"identifier"`
	Matches    []YaraXMatchInfo `json:"matches,omitempty"`
}

// YaraXRuleMatch represents the structured result of a matched YARA-X rule.
type YaraXRuleMatch struct {
	Rule      string             `json:"rule"`
	Namespace string             `json:"namespace,omitempty"`
	Tags      []string           `json:"tags,omitempty"`
	Metadata  map[string]any     `json:"metadata,omitempty"`
	Patterns  []YaraXPatternInfo `json:"patterns,omitempty"`
}

// ErrYaraXCgoRequired is returned when YARA-X is requested but its optional module
// has not been imported with CGO and the yarax build tag enabled.
var ErrYaraXCgoRequired = errors.New("yara-x action requires the optional yarax module, CGO, and build tag 'yarax'")

// YaraXActionProvider contains the YARA-X constructors supplied by the optional module.
type YaraXActionProvider struct {
	FromFiles func(name string, rulesFiles []string, ad *ActionDispatcher, fastScan bool, timeout time.Duration, maxMatchesPerPattern int) (Action, error)
	FromBytes func(name string, rulesData []byte, compiled bool, ad *ActionDispatcher, fastScan bool, timeout time.Duration, maxMatchesPerPattern int) (Action, error)
	WithRule  func(name string, rule any, ad *ActionDispatcher, fastScan bool, timeout time.Duration, maxMatchesPerPattern int) (Action, error)
	WithRules func(name string, rules any, ad *ActionDispatcher, fastScan bool, timeout time.Duration, maxMatchesPerPattern int) (Action, error)
}

var (
	yaraXProviderMu sync.RWMutex
	yaraXProvider   *YaraXActionProvider
)

// RegisterYaraXActionProvider registers constructors from the optional YARA-X module.
func RegisterYaraXActionProvider(provider YaraXActionProvider) error {
	if provider.FromFiles == nil || provider.FromBytes == nil || provider.WithRule == nil || provider.WithRules == nil {
		return errors.New("incomplete yara-x action provider")
	}

	yaraXProviderMu.Lock()
	defer yaraXProviderMu.Unlock()
	if yaraXProvider != nil {
		return errors.New("yara-x action provider already registered")
	}
	yaraXProvider = &provider
	return nil
}

func registeredYaraXProvider() *YaraXActionProvider {
	yaraXProviderMu.RLock()
	defer yaraXProviderMu.RUnlock()
	return yaraXProvider
}

// ActionYaraX is a compatibility wrapper around the implementation in the optional module.
type ActionYaraX struct {
	name   string
	action Action
}

func wrapYaraXAction(name string, action Action, err error) (*ActionYaraX, error) {
	if err != nil {
		return nil, err
	}
	if action == nil {
		return nil, errors.New("yara-x action provider returned a nil action")
	}
	return &ActionYaraX{name: name, action: action}, nil
}

// NewActionYaraXFromFiles creates and registers an action using the optional YARA-X module.
func NewActionYaraXFromFiles(name string, rulesFiles []string, ad *ActionDispatcher, fastScan bool, timeout time.Duration, maxMatchesPerPattern int) (*ActionYaraX, error) {
	provider := registeredYaraXProvider()
	if provider == nil {
		return nil, ErrYaraXCgoRequired
	}
	action, err := provider.FromFiles(name, rulesFiles, ad, fastScan, timeout, maxMatchesPerPattern)
	return wrapYaraXAction(name, action, err)
}

// NewActionYaraX creates an action from source or precompiled YARA-X rules.
func NewActionYaraX(name string, rulesData []byte, compiled bool, ad *ActionDispatcher, fastScan bool, timeout time.Duration, maxMatchesPerPattern int) (*ActionYaraX, error) {
	provider := registeredYaraXProvider()
	if provider == nil {
		return nil, ErrYaraXCgoRequired
	}
	action, err := provider.FromBytes(name, rulesData, compiled, ad, fastScan, timeout, maxMatchesPerPattern)
	return wrapYaraXAction(name, action, err)
}

// NewActionYaraXWithRule creates an action from one compiled YARA-X rules object.
func NewActionYaraXWithRule(name string, rule any, ad *ActionDispatcher, fastScan bool, timeout time.Duration, maxMatchesPerPattern int) (*ActionYaraX, error) {
	provider := registeredYaraXProvider()
	if provider == nil {
		return nil, ErrYaraXCgoRequired
	}
	action, err := provider.WithRule(name, rule, ad, fastScan, timeout, maxMatchesPerPattern)
	return wrapYaraXAction(name, action, err)
}

// NewActionYaraXWithRules creates an action from compiled YARA-X rules objects.
func NewActionYaraXWithRules(name string, rules any, ad *ActionDispatcher, fastScan bool, timeout time.Duration, maxMatchesPerPattern int) (*ActionYaraX, error) {
	provider := registeredYaraXProvider()
	if provider == nil {
		return nil, ErrYaraXCgoRequired
	}
	action, err := provider.WithRules(name, rules, ad, fastScan, timeout, maxMatchesPerPattern)
	return wrapYaraXAction(name, action, err)
}

func (ay *ActionYaraX) CanHandle(contentType string, filename string) bool {
	return ay != nil && ay.action != nil && ay.action.CanHandle(contentType, filename)
}

func (ay *ActionYaraX) GetWeight() uint {
	if ay == nil || ay.action == nil {
		return 15
	}
	return ay.action.GetWeight()
}

func (ay *ActionYaraX) GetCaps() ActionCapability {
	if ay == nil || ay.action == nil {
		return ACTFILEHEAD | ACTSTREAM
	}
	return ay.action.GetCaps()
}

func (ay *ActionYaraX) GetName() string {
	if ay == nil || ay.action == nil {
		if ay == nil || ay.name == "" {
			return NameYaraX
		}
		return ay.name
	}
	return ay.action.GetName()
}

func (ay *ActionYaraX) Close() error {
	if ay == nil || ay.action == nil {
		return nil
	}
	if closer, ok := ay.action.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

func (ay *ActionYaraX) DoV2(ctx context.Context, filename string) (*ResultV2, error) {
	if ay == nil || ay.action == nil {
		return nil, ErrYaraXCgoRequired
	}
	return ay.action.DoV2(ctx, filename)
}

func (ay *ActionYaraX) Stream(ctx context.Context, contentType string, reader io.Reader, filename string) (*ResultV2, error) {
	if ay == nil || ay.action == nil {
		return nil, ErrYaraXCgoRequired
	}
	return ay.action.Stream(ctx, contentType, reader, filename)
}

var (
	_ Action    = &ActionYaraX{}
	_ io.Closer = &ActionYaraX{}
)
