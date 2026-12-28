//go:build cgo && govips

package govips

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type concurrentSample struct {
	name      string
	mimeType  string
	format    string
	width     int
	height    int
	data      []byte
	expectExf bool
}

func buildConcurrentSamples(t *testing.T, count int) []concurrentSample {
	t.Helper()
	samples := make([]concurrentSample, 0, count)
	for i := range count {
		w := 16 + i*4
		h := 12 + i*3
		if i%2 == 0 {
			samples = append(samples, concurrentSample{
				name:     fmt.Sprintf("sample_%d.png", i),
				mimeType: "image/png",
				format:   "PNG",
				width:    w,
				height:   h,
				data:     createTestPNG(t, w, h),
			})
		} else {
			samples = append(samples, concurrentSample{
				name:      fmt.Sprintf("sample_%d.jpg", i),
				mimeType:  "image/jpeg",
				format:    "JPEG",
				width:     w,
				height:    h,
				data:      createTestJPEGWithExif(t, w, h),
				expectExf: true,
			})
		}
	}
	return samples
}

func assertSampleResult(t *testing.T, res *ResultV2, sample concurrentSample, expectedName string, expectType bool) {
	t.Helper()
	if !assert.NotNil(t, res) {
		return
	}
	assert.Equal(t, uint(sample.width), res.Width)
	assert.Equal(t, uint(sample.height), res.Height)
	assert.Contains(t, res.Mimetypes, sample.mimeType)
	if expectType {
		assert.Equal(t, "image", res.Type)
		assert.Equal(t, sample.format, res.Subtype)
	}

	meta, ok := res.Metadata[NameIdentify].(IdentifyMetadata)
	if !assert.True(t, ok, "expected IdentifyMetadata for %s", expectedName) {
		return
	}
	assert.Equal(t, "govips", meta.Engine)
	assert.Equal(t, expectedName, meta.Name)
	assert.Equal(t, sample.width, meta.Width)
	assert.Equal(t, sample.height, meta.Height)
	assert.Equal(t, sample.format, meta.Format)
	assert.Equal(t, sample.mimeType, meta.MimeType)
	if sample.expectExf {
		assert.True(t, meta.HasExif)
		assert.Equal(t, "TestCamera", meta.Exif["Make"])
		assert.Equal(t, "GoVips-1000", meta.Exif["Model"])
	}
}

func TestActionIdentifyGoVips_ConcurrentStream(t *testing.T) {
	const (
		workers    = 16
		iterations = 4
	)
	samples := buildConcurrentSamples(t, workers)
	action := NewActionIdentifyGoVips(NameIdentify, "", "", false, 10*time.Second, false, nil)
	require.NotNil(t, action)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			<-start
			sample := samples[workerID]
			for range iterations {
				res, err := action.Stream(context.Background(), sample.mimeType, bytes.NewReader(sample.data), sample.name)
				assert.NoError(t, err)
				assertSampleResult(t, res, sample, sample.name, true)
			}
		}(w)
	}
	close(start)
	wg.Wait()
}

func TestActionIdentifyGoVips_ConcurrentDoV2(t *testing.T) {
	const (
		workers    = 16
		iterations = 4
	)
	samples := buildConcurrentSamples(t, workers)
	dir := t.TempDir()
	paths := make([]string, len(samples))
	for i, s := range samples {
		p := filepath.Join(dir, s.name)
		require.NoError(t, os.WriteFile(p, s.data, 0644))
		paths[i] = p
	}

	action := NewActionIdentifyGoVips(NameIdentify, "", "", false, 10*time.Second, false, nil)
	require.NotNil(t, action)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			<-start
			sample := samples[workerID]
			path := paths[workerID]
			for range iterations {
				res, err := action.DoV2(context.Background(), path)
				assert.NoError(t, err)
				assertSampleResult(t, res, sample, path, false)
			}
		}(w)
	}
	close(start)
	wg.Wait()
}

func TestActionIdentifyGoVips_ConcurrentMixedStreamAndDoV2(t *testing.T) {
	const (
		workers    = 16
		iterations = 3
	)
	samples := buildConcurrentSamples(t, workers)
	dir := t.TempDir()
	paths := make([]string, len(samples))
	for i, s := range samples {
		p := filepath.Join(dir, s.name)
		require.NoError(t, os.WriteFile(p, s.data, 0644))
		paths[i] = p
	}

	action := NewActionIdentifyGoVips(NameIdentify, "", "", false, 10*time.Second, false, nil)
	require.NotNil(t, action)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			<-start
			sample := samples[workerID]
			path := paths[workerID]
			for iter := range iterations {
				assert.True(t, action.CanHandle(sample.mimeType, sample.name))
				assert.Equal(t, NameIdentify, action.GetName())
				if (workerID+iter)%2 == 0 {
					res, err := action.Stream(context.Background(), sample.mimeType, bytes.NewReader(sample.data), sample.name)
					assert.NoError(t, err)
					assertSampleResult(t, res, sample, sample.name, true)
				} else {
					res, err := action.DoV2(context.Background(), path)
					assert.NoError(t, err)
					assertSampleResult(t, res, sample, path, false)
				}
			}
		}(w)
	}
	close(start)
	wg.Wait()
}

func TestActionIdentifyGoVips_ConcurrentDispatcherStreamContext(t *testing.T) {
	const (
		workers    = 12
		iterations = 3
	)
	samples := buildConcurrentSamples(t, workers)
	ad := NewActionDispatcher(nil)
	action := NewActionIdentifyGoVips(NameIdentify, "", "", false, 10*time.Second, false, ad)
	require.NotNil(t, action)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			<-start
			sample := samples[workerID]
			for range iterations {
				res, err := ad.StreamContext(
					context.Background(),
					bytes.NewReader(sample.data),
					[]string{sample.name},
					[]string{NameIdentify},
				)
				assert.NoError(t, err)
				assertSampleResult(t, res, sample, sample.name, true)
			}
		}(w)
	}
	close(start)
	wg.Wait()
}

func TestActionIdentifyGoVips_ContextCanceledAndTimeout(t *testing.T) {
	data := createTestPNG(t, 10, 10)
	path := filepath.Join(t.TempDir(), "cancel.png")
	require.NoError(t, os.WriteFile(path, data, 0644))

	action := NewActionIdentifyGoVips(NameIdentify, "", "", false, 50*time.Millisecond, false, nil)
	require.NotNil(t, action)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res, err := action.Stream(ctx, "image/png", bytes.NewReader(data), "cancel.png")
	require.Nil(t, res)
	require.ErrorIs(t, err, context.Canceled)

	res, err = action.DoV2(ctx, path)
	require.Nil(t, res)
	require.ErrorIs(t, err, context.Canceled)

	// Verify withTimeout attaches a deadline when ai.timeout > 0.
	goVipsAction := action.(*ActionIdentifyGoVips)
	tCtx, tCancel := goVipsAction.withTimeout(context.Background())
	defer tCancel()
	_, ok := tCtx.Deadline()
	require.True(t, ok)

	// Verify withTimeout does not attach a deadline when ai.timeout == 0.
	noTimeout := &ActionIdentifyGoVips{name: NameIdentify, timeout: 0}
	ntCtx, ntCancel := noTimeout.withTimeout(context.Background())
	defer ntCancel()
	_, ok = ntCtx.Deadline()
	require.False(t, ok)
}
