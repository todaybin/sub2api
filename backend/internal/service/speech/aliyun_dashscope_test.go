// Copyright (c) 2026 WorkMesh. 保留所有权利。
package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	ws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

func TestDashScopeASRTaskLifecycle(t *testing.T) {
	for _, modelID := range []string{"qwen-audio-3.1-asr-flash-streaming", "fun-asr-realtime"} {
		t.Run(modelID, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get("X-DashScope-WorkSpace") != "fixture-workspace" {
					w.WriteHeader(401)
					return
				}
				conn, err := ws.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = conn.CloseNow() }()
				var request struct {
					Header struct {
						TaskID string `json:"task_id"`
						Action string
					}
					Payload struct{ Model string }
				}
				_, raw, err := conn.Read(ctx)
				if err != nil || json.Unmarshal(raw, &request) != nil || request.Header.Action != "run-task" || request.Payload.Model != modelID {
					return
				}
				event := func(name string, payload any) {
					data, _ := json.Marshal(map[string]any{"header": map[string]any{"task_id": request.Header.TaskID, "event": name}, "payload": payload})
					_ = conn.Write(ctx, ws.MessageText, data)
				}
				event("task-started", map[string]any{})
				kind, _, err := conn.Read(ctx)
				if err != nil || kind != ws.MessageBinary {
					return
				}
				for _, final := range []bool{false, true} {
					event("result-generated", map[string]any{"output": map[string]any{"sentence": map[string]any{"sentence_id": 1, "begin_time": 0, "end_time": 500, "text": "你好", "sentence_end": final}}})
				}
				_, raw, err = conn.Read(ctx)
				if err != nil || json.Unmarshal(raw, &request) != nil || request.Header.Action != "finish-task" {
					return
				}
				event("task-finished", map[string]any{})
			}))
			defer server.Close()
			target, _ := url.Parse(server.URL)
			adapter := Aliyun{Client: &http.Client{Transport: speechFixtureTransport{target}}}
			var segments []Segment
			stream, err := adapter.StartASR(ctx, Model{Engine: "dashscope", Region: "cn-beijing", UpstreamModel: modelID, Languages: []string{"auto"}}, Credentials{APIKey: "fixture-key", WorkspaceID: "fixture-workspace"}, "", func(s Segment) error { segments = append(segments, s); return nil })
			require.NoError(t, err)
			defer func() { _ = stream.Close() }()
			require.NoError(t, stream.Send(ctx, make([]byte, 3200)))
			require.NoError(t, stream.Finish(ctx))
			require.Len(t, segments, 2)
			require.False(t, segments[0].Final)
			require.True(t, segments[1].Final)
			require.Equal(t, segments[0].ID, segments[1].ID)
		})
	}
}

func TestDashScopeASRRejectsInvalidCredentialsAndModels(t *testing.T) {
	price := 1000.0
	model := Model{ID: "qwen", Label: "识别", Kind: "asr", Provider: "aliyun", Engine: "dashscope", Region: "cn-beijing", UpstreamModel: "qwen-audio-3.1-asr-flash-streaming", Languages: []string{"auto"}, Groups: []int64{16}, AccountID: 1, Version: "v1", PointsPerMinute: &price, Unit: "seconds", Enabled: true, Default: true}
	require.NoError(t, model.Validate())
	model.Region = "cn-shanghai"
	require.Error(t, model.Validate())
	model.Region = "cn-beijing"
	model.Enabled = false
	require.Error(t, model.Validate())
	_, err := (Aliyun{}).StartASR(context.Background(), model, Credentials{APIKey: "fixture"}, "auto", func(Segment) error { return nil })
	require.ErrorIs(t, err, ErrUnavailable)
}

// TestLiveAliyunDashScope 仅显式指定凭据及测试音频时调用真实付费接口。
func TestLiveAliyunDashScope(t *testing.T) {
	keyPath, audioPath := os.Getenv("WORKMESH_SPEECH_LIVE_KEYS"), os.Getenv("WORKMESH_SPEECH_LIVE_AUDIO")
	if keyPath == "" || audioPath == "" {
		t.Skip("未启用真实百炼语音测试")
	}
	raw, err := os.ReadFile(keyPath)
	require.NoError(t, err)
	text := string(raw)
	section := strings.SplitN(text, "阿里百炼", 2)
	if len(section) == 2 {
		text = strings.SplitN(section[1], "字节火山", 2)[0]
	}
	key := regexp.MustCompile(`sk-[A-Za-z0-9_./+=-]+`).FindString(text)
	workspaceMatch := regexp.MustCompile(`(?im)workspaceId\s*[,，:：=]\s*([A-Za-z0-9-]+)`).FindStringSubmatch(text)
	require.NotEmpty(t, key, "未找到百炼测试密钥")
	require.Len(t, workspaceMatch, 2, "未找到百炼业务空间")
	credentials := Credentials{APIKey: key, WorkspaceID: workspaceMatch[1]}
	wav, err := os.ReadFile(audioPath)
	require.NoError(t, err)
	var pcm []byte
	for offset := 12; offset+8 <= len(wav); {
		size := int(binary.LittleEndian.Uint32(wav[offset+4:]))
		start := offset + 8
		if size < 0 || start+size > len(wav) {
			t.Fatal("测试音频格式无效")
		}
		if string(wav[offset:offset+4]) == "fmt " {
			require.GreaterOrEqual(t, size, 16)
			require.EqualValues(t, 1, binary.LittleEndian.Uint16(wav[start:]))
			require.EqualValues(t, 1, binary.LittleEndian.Uint16(wav[start+2:]))
			require.EqualValues(t, 16000, binary.LittleEndian.Uint32(wav[start+4:]))
			require.EqualValues(t, 16, binary.LittleEndian.Uint16(wav[start+14:]))
		}
		if string(wav[offset:offset+4]) == "data" {
			pcm = wav[start : start+size]
		}
		offset = start + size + (size % 2)
	}
	require.NotEmpty(t, pcm)
	if len(pcm) > 9*32000 {
		pcm = pcm[:9*32000]
	}
	for _, modelID := range []string{"qwen-audio-3.1-asr-flash-streaming", "fun-asr-realtime"} {
		t.Run(modelID, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			ctx = WithProviderRequestID(ctx, ProviderRequestID(modelID+time.Now().UTC().Format(time.RFC3339Nano)))
			var finals []string
			stream, err := (Aliyun{}).StartASR(ctx, Model{Engine: "dashscope", Region: "cn-beijing", UpstreamModel: modelID, Languages: []string{"auto"}}, credentials, "auto", func(s Segment) error {
				if s.Final {
					finals = append(finals, s.Text)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("启动失败 %s", safeLiveError(err))
			}
			defer func() { _ = stream.Close() }()
			for offset := 0; offset < len(pcm); offset += 3200 {
				end := offset + 3200
				if end > len(pcm) {
					end = len(pcm)
				}
				if err = stream.Send(ctx, pcm[offset:end]); err != nil {
					t.Fatalf("发送失败 %s", safeLiveError(err))
				}
				time.Sleep(100 * time.Millisecond)
			}
			if err = stream.Finish(ctx); err != nil {
				t.Fatalf("结束失败 %s", safeLiveError(err))
			}
			require.NotEmpty(t, strings.Join(finals, ""))
			t.Logf("识别成功，输入秒数=%.3f，最终文本=%s", float64(len(pcm))/32000, strings.Join(finals, ""))
		})
	}
	t.Run("cosyvoice-v3-flash", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		var audio bytes.Buffer
		_, err := (Aliyun{}).Synthesize(ctx, Model{UpstreamModel: "cosyvoice-v3-flash", Region: "cn-beijing"}, credentials, "你好，这是云端语音测试。", "longanyang", func(p []byte) error { _, e := audio.Write(p); return e })
		if err != nil {
			t.Fatalf("合成失败 %s", safeLiveError(err))
		}
		require.Greater(t, audio.Len(), 3200)
		t.Logf("一句话合成成功，输出秒数=%.3f", float64(audio.Len())/32000)
	})
}

// TestLiveAliyunCosyVoiceStreaming 验证结束输入前收到真实音频。
func TestLiveAliyunCosyVoiceStreaming(t *testing.T) {
	keyPath := os.Getenv("WORKMESH_SPEECH_LIVE_KEYS")
	if keyPath == "" {
		t.Skip("未启用真实百炼合成测试")
	}
	raw, err := os.ReadFile(keyPath)
	require.NoError(t, err)
	text := string(raw)
	parts := strings.SplitN(text, "阿里百炼", 2)
	if len(parts) == 2 {
		text = strings.SplitN(parts[1], "字节火山", 2)[0]
	}
	key := regexp.MustCompile(`sk-[A-Za-z0-9_./+=-]+`).FindString(text)
	require.NotEmpty(t, key)
	credentials := Credentials{APIKey: key}
	workspace := regexp.MustCompile(`(?im)workspaceId\s*[,，:：=]\s*([A-Za-z0-9-]+)`).FindStringSubmatch(text)
	if len(workspace) == 2 {
		credentials.WorkspaceID = workspace[1]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	stream, err := (Aliyun{}).StartSynthesis(ctx, Model{UpstreamModel: "cosyvoice-v3-flash", Region: "cn-beijing"}, credentials, "longanyang")
	if err != nil {
		t.Fatalf("启动失败 %s", safeLiveError(err))
	}
	defer func() { _ = stream.Close() }()
	firstAudio := make(chan struct{}, 1)
	type result struct {
		size int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		size := 0
		_, err := stream.Receive(ctx, func(p []byte) error {
			size += len(p)
			select {
			case firstAudio <- struct{}{}:
			default:
			}
			return nil
		})
		done <- result{size, err}
	}()
	require.NoError(t, stream.Send(ctx, "你好，这是实时语音合成测试。"))
	select {
	case <-firstAudio:
	case outcome := <-done:
		if outcome.err != nil {
			t.Fatalf("提前结束 %s", safeLiveError(outcome.err))
		}
		t.Fatal("首段音频到达前合成已结束")
	case <-ctx.Done():
		t.Fatal("等待首段音频超时")
	}
	require.NoError(t, stream.Send(ctx, "测试完成。"))
	require.NoError(t, stream.Finish(ctx))
	select {
	case outcome := <-done:
		if outcome.err != nil {
			t.Fatalf("合成失败 %s", safeLiveError(outcome.err))
		}
		require.Greater(t, outcome.size, 3200)
		t.Logf("实时合成成功，输出秒数=%.3f", float64(outcome.size)/32000)
	case <-ctx.Done():
		t.Fatal("等待合成结束超时")
	}
}
