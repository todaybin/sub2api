// Copyright (c) 2026 WorkMesh. 保留所有权利。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenPlatformExternalIDRoundTrip(t *testing.T) {
	value, err := OpenPlatformExternalID("%20%E5%AE%A2%E6%88%B7%2B%2520%20", "percent-utf8")
	require.NoError(t, err)
	require.Equal(t, " 客户+%20 ", value)
	value, err = OpenPlatformExternalID("User%20", "")
	require.NoError(t, err)
	require.Equal(t, "User%20", value)
	for _, input := range []string{"%0A", "%", "%FF"} {
		_, err = OpenPlatformExternalID(input, "percent-utf8")
		require.Error(t, err)
	}
}

func TestOpenPlatformVideoResult(t *testing.T) {
	task := &OpenPlatformVideoTask{TaskID: "task", Pending: GrokVideoPendingBilling{Model: "grok-imagine-video", VideoResolution: "720p", VideoDurationSeconds: 8}}
	got, state, err := openPlatformVideoResult(task, []byte(`{"status":"done","video":{"url":"https://example.com/video.mp4","duration":7}}`))
	require.NoError(t, err)
	require.Equal(t, "settled", state)
	require.Equal(t, 7, got.VideoDurationSeconds)
	require.Equal(t, "720p", got.VideoResolution)
	task.Endpoint = SeedanceEndpointCreate
	got, state, err = openPlatformVideoResult(task, []byte(`{"status":"succeeded","usage":{"completion_tokens":42}}`))
	require.NoError(t, err)
	require.Equal(t, "settled", state)
	require.Equal(t, 42, got.Usage.OutputTokens)
	_, _, err = openPlatformVideoResult(task, []byte(`{"status":"succeeded"}`))
	require.Error(t, err)
	got, state, err = openPlatformVideoResult(task, []byte(`{"status":"failed"}`))
	require.NoError(t, err)
	require.Nil(t, got)
	require.Equal(t, "failed", state)
}

func TestOpenPlatformWebhookRetrySchedule(t *testing.T) {
	require.Equal(t, 20, openPlatformMaxAttempts)
	expected := []int{1, 5, 10, 20, 30, 60, 120, 240, 480, 960, 1920, 3840, 7680, 15360, 30720, 61440, 122880, 245760, 491520}
	for i, min := range expected {
		require.Equal(t, time.Duration(min)*time.Minute, openPlatformRetryDelay(i+1))
	}
}
