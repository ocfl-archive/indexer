package indexer

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type stubWeightAction struct {
	name   string
	weight uint
	delay  time.Duration
	res    *ResultV2
}

func (s *stubWeightAction) Stream(_ context.Context, _ string, r io.Reader, _ string) (*ResultV2, error) {
	_, _ = io.Copy(io.Discard, r)
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	return s.res, nil
}
func (s *stubWeightAction) DoV2(_ context.Context, _ string) (*ResultV2, error) { return s.res, nil }
func (s *stubWeightAction) CanHandle(_ string, _ string) bool                   { return true }
func (s *stubWeightAction) GetName() string                                     { return s.name }
func (s *stubWeightAction) GetCaps() ActionCapability                           { return ACTFILEHEAD | ACTSTREAM }
func (s *stubWeightAction) GetWeight() uint                                     { return s.weight }

func TestStreamContextDeterministicWeightOrder(t *testing.T) {
	ad := NewActionDispatcher(nil)
	// Give the lower-weight action a delay so it finishes AFTER the higher-weight action.
	ad.RegisterAction(&stubWeightAction{
		name:   "siegfried",
		weight: 10,
		delay:  40 * time.Millisecond,
		res: &ResultV2{
			Mimetypes: []string{"application/mp4"},
			Type:      "application",
			Subtype:   "mp4",
			Metadata:  map[string]any{},
			Errors:    map[string]string{},
		},
	})
	ad.RegisterAction(&stubWeightAction{
		name:   "ffprobe",
		weight: 50,
		res: &ResultV2{
			Mimetypes: []string{"video/mp4"},
			Type:      "video",
			Subtype:   "mov,mp4,m4a,3gp,3g2,mj2",
			Duration:  120,
			Metadata:  map[string]any{},
			Errors:    map[string]string{},
		},
	})

	res, err := ad.StreamContext(context.Background(), bytes.NewReader([]byte("dummy")), []string{"test.mp4"}, []string{"siegfried", "ffprobe"})
	require.NoError(t, err)
	require.Equal(t, "video", res.Type)
	require.Equal(t, "mov,mp4,m4a,3gp,3g2,mj2", res.Subtype)
	require.Equal(t, uint(120), res.Duration)
}

func TestDeriveTypeFromMimetype(t *testing.T) {
	r := &ResultV2{Mimetype: "audio/mpeg"}
	deriveTypeFromMimetype(r)
	require.Equal(t, "audio", r.Type)
	require.Equal(t, "mpeg", r.Subtype)

	rExisting := &ResultV2{Mimetype: "application/mp4", Type: "video", Subtype: "mp4"}
	deriveTypeFromMimetype(rExisting)
	require.Equal(t, "video", rExisting.Type)
	require.Equal(t, "mp4", rExisting.Subtype)
}
