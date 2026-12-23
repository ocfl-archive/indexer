//go:build cgo && yarax

package yarax

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/je4/utils/v2/pkg/zLogger"
	core "github.com/ocfl-archive/indexer/v3/pkg/indexer"
	"github.com/ocfl-archive/indexer/v3/pkg/util"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestYaraX_Integration_InitIndexerAndDispatcher(t *testing.T) {
	ruleFile := filepath.Join(t.TempDir(), "integration.yar")
	rule := `
rule OptionalModuleIntegration {
    meta:
        mime = "application/x-yarax-integration"
        pronom = "fmt/yarax-integration"
    strings:
        $marker = "YARAX_PROVIDER_INTEGRATION"
    condition:
        $marker
}
`
	require.NoError(t, os.WriteFile(ruleFile, []byte(rule), 0644))

	config := &core.Config{
		YaraX: core.ConfigYaraX{
			Enabled:    true,
			RulesFiles: []string{ruleFile},
		},
	}
	log := zerolog.New(io.Discard)
	var logger zLogger.ZLogger = &log

	idx, actions, closer, err := util.InitIndexer(config, logger)
	require.NoError(t, err)
	require.NotNil(t, idx)
	require.NotNil(t, closer)
	defer func() {
		require.NoError(t, closer.Close())
	}()
	require.Contains(t, actions, core.NameYaraX)

	result, err := idx.ActionDispatcher().StreamContext(
		context.Background(),
		strings.NewReader("prefix YARAX_PROVIDER_INTEGRATION suffix"),
		[]string{"sample.txt"},
		actions,
	)
	require.NoError(t, err)
	require.Contains(t, result.Mimetypes, "application/x-yarax-integration")
	require.Contains(t, result.Pronoms, "fmt/yarax-integration")

	matches, ok := result.Metadata[core.NameYaraX].([]core.YaraXRuleMatch)
	require.True(t, ok)
	require.Len(t, matches, 1)
	require.Equal(t, "OptionalModuleIntegration", matches[0].Rule)
}
