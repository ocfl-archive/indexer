package indexer

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestActionFFProbeParseOutput(t *testing.T) {
	af := &ActionFFProbe{name: NameFFProbe}

	t.Run("mp3 with embedded attached_pic stays audio", func(t *testing.T) {
		raw := `{
			"streams": [
				{"index": 0, "codec_type": "audio", "duration": "124.133875"},
				{"index": 1, "codec_type": "video", "width": 48, "height": 48, "disposition": {"attached_pic": 1}}
			],
			"format": {"format_name": "mp3", "duration": "124.133878"}
		}`
		res, err := af.parseFFProbeOutput([]byte(raw))
		require.NoError(t, err)
		require.Equal(t, "audio", res.Type)
		require.Equal(t, "mp3", res.Subtype)
		require.Equal(t, uint(124), res.Duration)
		require.Equal(t, uint(0), res.Width)
		require.Equal(t, uint(0), res.Height)
	})

	t.Run("real video stream sets type video and dimensions", func(t *testing.T) {
		raw := `{
			"streams": [
				{"index": 0, "codec_type": "video", "width": 1920, "height": 1080, "disposition": {"attached_pic": 0}},
				{"index": 1, "codec_type": "audio"}
			],
			"format": {"format_name": "mov,mp4,m4a,3gp,3g2,mj2", "duration": "120.5"}
		}`
		res, err := af.parseFFProbeOutput([]byte(raw))
		require.NoError(t, err)
		require.Equal(t, "video", res.Type)
		require.Equal(t, "mov,mp4,m4a,3gp,3g2,mj2", res.Subtype)
		require.Equal(t, uint(120), res.Duration)
		require.Equal(t, uint(1920), res.Width)
		require.Equal(t, uint(1080), res.Height)
	})

	t.Run("falls back to stream duration when format duration missing", func(t *testing.T) {
		raw := `{
			"streams": [
				{"index": 0, "codec_type": "audio", "duration": "38.325986"}
			],
			"format": {"format_name": "ogg"}
		}`
		res, err := af.parseFFProbeOutput([]byte(raw))
		require.NoError(t, err)
		require.Equal(t, "audio", res.Type)
		require.Equal(t, "ogg", res.Subtype)
		require.Equal(t, uint(38), res.Duration)
	})
}

func TestActionFFProbeParseStreamPackets(t *testing.T) {
	af := &ActionFFProbe{name: NameFFProbe}
	raw := `{
		"packets": [
			{"pts_time": "-0.002902", "duration_time": "0.002902", "side_data_list": [{}]},
			{"pts_time": "38.279546", "duration_time": "0.023220"},
			{"pts_time": "38.302766", "duration_time": "0.023220"}
		],
		"streams": [
			{"index": 0, "codec_type": "audio"}
		],
		"format": {"format_name": "ogg", "size": "0"}
	}`
	res, err := af.parseFFProbeStream(strings.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, "audio", res.Type)
	require.Equal(t, "ogg", res.Subtype)
	require.Equal(t, uint(38), res.Duration)
}

func TestActionFFProbeStreamAudioPayload(t *testing.T) {
	ffprobePath, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not available in PATH")
	}
	payloadRoot := `D:\daten\aiptest\payload`
	entries, err := os.ReadDir(payloadRoot)
	if err != nil {
		t.Skip("test payload directory not present")
	}
	var audioDir string
	for _, e := range entries {
		if e.IsDir() && strings.Contains(strings.ToLower(e.Name()), "audio") {
			audioDir = filepath.Join(payloadRoot, e.Name())
			break
		}
	}
	if audioDir == "" {
		t.Skip("audio payload directory not found")
	}
	files, err := os.ReadDir(audioDir)
	require.NoError(t, err)

	af := &ActionFFProbe{name: NameFFProbe, ffprobe: ffprobePath, timeout: 15 * time.Second, caps: ACTFILEHEAD | ACTSTREAM}
	checked := 0
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(f.Name()))
		if ext != ".mp3" && ext != ".ogg" {
			continue
		}
		fullPath := filepath.Join(audioDir, f.Name())
		fp, err := os.Open(fullPath)
		require.NoError(t, err)
		// Wrap as non-seekable reader to force pipe behavior matching ActionDispatcher.StreamContext.
		res, err := af.Stream(context.Background(), "application/octet-stream", io.NopCloser(fp), f.Name())
		_ = fp.Close()
		require.NoError(t, err, "file %s", f.Name())
		require.NotNil(t, res, "file %s", f.Name())
		require.Equal(t, "audio", res.Type, "file %s", f.Name())
		require.Greater(t, res.Duration, uint(0), "file %s should have non-zero duration", f.Name())
		t.Logf("%s -> type=%s subtype=%s duration=%ds", f.Name(), res.Type, res.Subtype, res.Duration)
		checked++
	}
	require.Greater(t, checked, 0)
}
