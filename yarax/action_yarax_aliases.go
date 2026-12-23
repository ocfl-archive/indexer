package yarax

import indexer "github.com/ocfl-archive/indexer/v3/pkg/indexer"

type (
	Action           = indexer.Action
	ActionCapability = indexer.ActionCapability
	ActionDispatcher = indexer.ActionDispatcher
	ResultV2         = indexer.ResultV2
	YaraXMatchInfo   = indexer.YaraXMatchInfo
	YaraXPatternInfo = indexer.YaraXPatternInfo
	YaraXRuleMatch   = indexer.YaraXRuleMatch
)

const (
	NameYaraX   = indexer.NameYaraX
	ACTFILEHEAD = indexer.ACTFILEHEAD
	ACTSTREAM   = indexer.ACTSTREAM
)

func NewActionDispatcher(mimeRelevance map[int]indexer.MimeWeightString) *ActionDispatcher {
	return indexer.NewActionDispatcher(mimeRelevance)
}

func NewResultV2() *ResultV2 {
	return indexer.NewResultV2()
}
