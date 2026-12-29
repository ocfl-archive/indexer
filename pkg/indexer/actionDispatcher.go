package indexer

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"emperror.dev/errors"
	iou "github.com/je4/utils/v2/pkg/io"
)

// ActionDispatcher coordinates registered identification and metadata extraction actions,
// manages streaming fan-out across multiple actions, and sorts/aggregates the results.
type ActionDispatcher struct {
	mimeRelevance []MimeWeight
	actions       map[string]Action
}

// NewActionDispatcher creates a new ActionDispatcher initialized with MIME relevance weighting rules.
func NewActionDispatcher(mimeRelevance map[int]MimeWeightString) *ActionDispatcher {
	ad := &ActionDispatcher{
		mimeRelevance: []MimeWeight{},
		actions:       map[string]Action{},
	}
	for _, mime := range mimeRelevance {
		ad.mimeRelevance = append(ad.mimeRelevance, MimeWeight{
			weight: mime.Weight,
			regexp: regexp.MustCompile(mime.Regexp),
		})
	}
	slices.SortFunc(ad.mimeRelevance, func(i, j MimeWeight) int {
		if i.weight == j.weight {
			if len(i.regexp.String()) < len(j.regexp.String()) {
				return 1
			} else if len(i.regexp.String()) > len(j.regexp.String()) {
				return -1
			}
			return 0

		}
		if i.weight < j.weight {
			return 1
		}
		return -1
	})
	return ad
}

// GetActions returns a map of all registered actions indexed by their name.
func (ad *ActionDispatcher) GetActions() map[string]Action {
	return ad.actions
}

// Sort orders a slice of action names by ascending action weight.
func (ad *ActionDispatcher) Sort(actions []string) {
	sort.SliceStable(actions, func(i, j int) bool {
		return ad.actions[actions[i]].GetWeight() < ad.actions[actions[j]].GetWeight()
	})
}

// RegisterAction adds an Action instance to the dispatcher's registry.
func (ad *ActionDispatcher) RegisterAction(action Action) {
	ad.actions[action.GetName()] = action
}

// GetAction retrieves a registered action by name.
func (ad *ActionDispatcher) GetAction(name string) (Action, bool) {
	action, ok := ad.actions[name]
	return action, ok
}

// GetActionNames returns a slice of all registered action names.
func (ad *ActionDispatcher) GetActionNames() []string {
	var names []string
	for name := range ad.actions {
		names = append(names, name)
	}
	return names
}

// GetActionNamesByCaps returns the names of all registered actions matching the specified capability mask.
func (ad *ActionDispatcher) GetActionNamesByCaps(caps ActionCapability) []string {
	var names []string
	for name, action := range ad.actions {
		if action.GetCaps()&caps != 0 {
			names = append(names, name)
		}
	}
	return names
}

// Stream executes actions on the provided reader using context.Background().
//
// Deprecated: Use StreamContext instead to ensure proper cancellation and timeout handling.
func (ad *ActionDispatcher) Stream(sourceReader io.Reader, stateFiles []string, actions []string) (*ResultV2, error) {
	return ad.StreamContext(context.Background(), sourceReader, stateFiles, actions)
}

type actionResult struct {
	weight uint
	name   string
	result *ResultV2
}

func deriveTypeFromMimetype(result *ResultV2) {
	if result == nil || result.Type != "" || result.Mimetype == "" {
		return
	}
	idx := strings.IndexByte(result.Mimetype, ':')
	if idx >= 0 {
		result.Type = result.Mimetype[:idx]
		return
	}
	parts := strings.Split(result.Mimetype, "/")
	if len(parts) >= 2 {
		result.Type = parts[0]
		result.Subtype = parts[1]
	}
}

// StreamContext executes actions on the provided reader with context support.
func (ad *ActionDispatcher) StreamContext(ctx context.Context, sourceReader io.Reader, stateFiles []string, actions []string) (*ResultV2, error) {
	if len(stateFiles) == 0 {
		stateFiles = []string{""}
	}
	mimeReader, err := iou.NewMimeReader(sourceReader)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot create MimeReader for %s", stateFiles)
	}
	defer func() {
		_ = mimeReader.Close()
	}()
	contentType, _ := mimeReader.DetectContentType()
	parts := strings.Split(contentType, ";")
	contentType = parts[0]

	var actionWriters []*iou.WriteIgnoreCloser
	var wg = sync.WaitGroup{}
	results := make(chan actionResult, len(ad.actions))
	for _, actionStr := range actions {
		var found bool
		for _, action := range ad.actions {
			if actionStr == action.GetName() && action.GetCaps()&ACTSTREAM != 0 {
				found = true
				if contentType != "application/octet-stream" && !action.CanHandle(contentType, stateFiles[0]) {
					break
				}
				wg.Add(1)
				pr, pw := io.Pipe()
				actionWriters = append(actionWriters, iou.NewWriteIgnoreCloser(pw))
				go func(actionReader io.Reader, a Action) {
					defer wg.Done()
					// stream to actions
					result, err := a.Stream(ctx, contentType, actionReader, stateFiles[0])
					if err != nil {
						result = NewResultV2()
						result.Errors[a.GetName()] = err.Error()
					}
					// send result to channel
					if result != nil {
						results <- actionResult{
							weight: a.GetWeight(),
							name:   a.GetName(),
							result: result,
						}
					}
					// discard remaining data
					_, _ = io.Copy(io.Discard, actionReader)
				}(iou.NewReadIgnoreCloser(pr), action)
				break
			}
		}
		if !found {
			return nil, errors.Errorf("action '%s' not configured", actionStr)
		}
	}
	var actionBufferWriters []io.Writer
	for _, w := range actionWriters {
		actionBufferWriters = append(actionBufferWriters, bufio.NewWriterSize(w, 1024*1024))
		//		ws = append(ws, w)
	}
	multiWriter := io.MultiWriter(actionBufferWriters...)
	var errorList []error
	written, err := io.Copy(multiWriter, mimeReader)
	if err != nil {
		errorList = append(errorList, errors.Wrap(err, "cannot copy mimereader to actionwriter"))
	}
	for _, actionBufferWriter := range actionBufferWriters {
		// it's sure, that w is a bufio.Writer
		if err := actionBufferWriter.(*bufio.Writer).Flush(); err != nil {
			errorList = append(errorList, errors.Wrap(err, "cannot flush buffer"))
		}
	}
	for _, w := range actionWriters {
		if err := w.ForceClose(); err != nil {
			errorList = append(errorList, errors.Wrap(err, "cannot close buffer"))
		}
	}
	// error of copy
	if len(errorList) > 0 {
		return nil, errors.Wrap(errors.Combine(errorList...), "cannot copy stream to actions")
	}
	// wait for all actions to finish
	wg.Wait()
	close(results)
	var collected []actionResult
	for r := range results {
		collected = append(collected, r)
	}
	// Merge deterministically by ascending action weight so higher-weight
	// specialized actions (e.g. ffprobe, identify) refine earlier ones (e.g. siegfried).
	slices.SortFunc(collected, func(a, b actionResult) int {
		if c := cmp.Compare(a.weight, b.weight); c != 0 {
			return c
		}
		return cmp.Compare(a.name, b.name)
	})
	result := NewResultV2()
	for _, r := range collected {
		result.Merge(r.result)
	}

	// sort mimetypes by weight
	slices.Sort(result.Mimetypes)
	result.Mimetypes = slices.Compact(result.Mimetypes)
	if len(result.Mimetypes) == 0 && contentType != "" {
		result.Mimetypes = []string{contentType}
	}
	mimeMap := map[string]int{}
	for _, mimetype := range result.Mimetypes {
		mimeMap[mimetype] = 50
		for _, mr := range ad.mimeRelevance {
			if mr.regexp.MatchString(mimetype) {
				mimeMap[mimetype] = mr.weight
				break
			}
		}
	}
	slices.SortFunc(result.Mimetypes, func(a, b string) int {
		// higher weight means less in sorting
		return -cmp.Compare(mimeMap[a], mimeMap[b])
	})
	if len(result.Mimetypes) > 0 {
		result.Mimetype = result.Mimetypes[0]
	}
	if len(result.Pronoms) > 0 {
		result.Pronom = result.Pronoms[0]
	}

	deriveTypeFromMimetype(result)

	result.Size = uint64(written)
	return result, nil
}

// DoV2 executes actions on the provided file using context.Background().
//
// Deprecated: Use DoV2Context instead to ensure proper cancellation and timeout handling.
func (ad *ActionDispatcher) DoV2(filename string, stateFiles []string, actions []string) (*ResultV2, error) {
	return ad.DoV2Context(context.Background(), filename, stateFiles, actions)
}

// DoV2Context executes actions on the provided file with context support.
func (ad *ActionDispatcher) DoV2Context(ctx context.Context, filename string, stateFiles []string, actions []string) (*ResultV2, error) {
	if len(stateFiles) == 0 {
		stateFiles = append(stateFiles, "")
	}

	fp, err := os.Open(filename)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot open '%s'", filename)
	}
	defer func() {
		_ = fp.Close()
	}()
	data := bytes.Buffer{}
	w := bufio.NewWriter(&data)
	if _, err := io.CopyN(w, fp, 512); err != nil {
		return nil, errors.Wrapf(err, "cannot read file '%s'", filename)
	}
	contentType := http.DetectContentType(data.Bytes())

	results := &ResultV2{
		Errors:    map[string]string{},
		Mimetype:  contentType,
		Mimetypes: []string{contentType},
		Pronom:    "",
		Pronoms:   nil,
		Width:     0,
		Height:    0,
		Duration:  0,
		Size:      0,
		Metadata:  map[string]any{},
	}
	for _, actionStr := range actions {
		var found bool
		for _, action := range ad.actions {
			if actionStr == action.GetName() && action.GetCaps()&ACTSTREAM != 0 {
				found = true
				if !action.CanHandle(results.Mimetype, filename) {
					break
				}
				// stream to actions
				result, err := action.DoV2(ctx, filename)
				if err != nil {
					result = NewResultV2()
					result.Errors[action.GetName()] = err.Error()
				}
				// send result to channel
				if result != nil {
					results.Merge(result)
				}
				break
			}
		}
		if !found {
			return nil, errors.Errorf("action '%s' not configured", actionStr)
		}
	}

	// sort mimetypes by weight
	slices.Sort(results.Mimetypes)
	results.Mimetypes = slices.Compact(results.Mimetypes)
	mimeMap := map[string]int{}
	for _, mimetype := range results.Mimetypes {
		mimeMap[mimetype] = 50
		for _, mr := range ad.mimeRelevance {
			if mr.regexp.MatchString(mimetype) {
				mimeMap[mimetype] = mr.weight
				break
			}
		}
	}
	slices.SortFunc(results.Mimetypes, func(a, b string) int {
		// higher weight means less in sorting
		return cmp.Compare(mimeMap[a], mimeMap[b])
	})
	if len(results.Mimetypes) > 0 {
		results.Mimetype = results.Mimetypes[0]
	}
	if len(results.Pronoms) > 0 {
		results.Pronom = results.Pronoms[0]
	}

	deriveTypeFromMimetype(results)

	fi, err := os.Stat(filename)
	if err != nil {
		return nil, errors.Wrapf(err, "cannot stat '%s'", filename)
	}
	results.Size = uint64(fi.Size())
	return results, nil
}
