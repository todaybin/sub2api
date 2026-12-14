package speech

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	ws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

type speechFixtureTransport struct{ target *url.URL }

func (t speechFixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	copy.URL.Scheme, copy.URL.Host = t.target.Scheme, t.target.Host
	return http.DefaultTransport.RoundTrip(copy)
}

func TestSpeechStreamingSynthesisBeforeFinish(t *testing.T) {
	for _, provider := range []string{"aliyun", "volcengine"} {
		t.Run(provider, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := ws.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = conn.CloseNow() }()
				if provider == "aliyun" {
					fixtureAliyunStream(ctx, conn)
				} else {
					fixtureVolcStream(ctx, conn)
				}
			}))
			defer server.Close()
			target, err := url.Parse(server.URL)
			require.NoError(t, err)
			client := &http.Client{Transport: speechFixtureTransport{target}}
			var supplier StreamingSynthesizer = Aliyun{Client: client}
			if provider == "volcengine" {
				supplier = Volcengine{Client: client}
			}
			stream, err := supplier.StartSynthesis(WithProviderRequestID(ctx, "session"), Model{UpstreamModel: "fixture", ResourceID: "fixture"}, Credentials{APIKey: "fixture"}, "voice")
			require.NoError(t, err)
			defer func() { _ = stream.Close() }()
			audio := make(chan []byte, 1)
			type result struct {
				units int64
				err   error
			}
			finished := make(chan result, 1)
			go func() {
				units, err := stream.Receive(ctx, func(p []byte) error {
					audio <- p
					return nil
				})
				finished <- result{units, err}
			}()
			require.NoError(t, stream.Send(ctx, "语音。"))
			select {
			case pcm := <-audio:
				require.Equal(t, []byte{1, 2}, pcm)
			case premature := <-finished:
				t.Fatalf("供应商提前关闭: %v", premature.err)
			case <-ctx.Done():
				t.Fatal("结束文本前未收到音频")
			}
			require.NoError(t, stream.Finish(ctx))
			select {
			case summary := <-finished:
				require.NoError(t, summary.err)
				if provider == "volcengine" {
					require.EqualValues(t, 5, summary.units)
				}
			case <-ctx.Done():
				t.Fatal("未收到供应商结束事件")
			}
		})
	}
}

func fixtureAliyunStream(ctx context.Context, conn *ws.Conn) {
	readAction := func(expected string) bool {
		kind, data, err := conn.Read(ctx)
		var request struct{ Header struct{ Action string } }
		return err == nil && kind == ws.MessageText && json.Unmarshal(data, &request) == nil && request.Header.Action == expected
	}
	if !readAction("run-task") || conn.Write(ctx, ws.MessageText, []byte(`{"header":{"event":"task-started"}}`)) != nil {
		return
	}
	if !readAction("continue-task") || conn.Write(ctx, ws.MessageBinary, []byte{1, 2}) != nil {
		return
	}
	if readAction("finish-task") {
		_ = conn.Write(ctx, ws.MessageText, []byte(`{"header":{"event":"task-finished"}}`))
	}
}

func fixtureVolcStream(ctx context.Context, conn *ws.Conn) {
	readEvent := func(expected uint32, id string) bool {
		kind, data, err := conn.Read(ctx)
		if err != nil || kind != ws.MessageBinary || len(data) < 8 || data[1] != 0x14 {
			return false
		}
		if id == "" {
			return data[7] == byte(expected)
		}
		data[1] = 0x94
		event, err := decodeVolcSynthesisEvent(data)
		return err == nil && event.event == expected && event.id == id
	}
	writeEvent := func(event uint32, id string, data []byte, audio bool) error {
		packet := encodeVolcSynthesisFrame(event, id, data)
		packet[1] = 0x94
		if audio {
			packet[1], packet[2] = 0xb4, 0
		}
		return conn.Write(ctx, ws.MessageBinary, packet)
	}
	if !readEvent(volcStartConnection, "") || writeEvent(volcConnectionStarted, "connection", []byte("{}"), false) != nil {
		return
	}
	if !readEvent(volcStartSession, "session") || writeEvent(volcSessionStarted, "session", []byte("{}"), false) != nil {
		return
	}
	if !readEvent(volcTaskRequest, "session") || writeEvent(volcTTSAudio, "session", []byte{1, 2}, true) != nil {
		return
	}
	if readEvent(volcFinishSession, "session") {
		_ = writeEvent(volcSessionFinished, "session", []byte(`{"status_code":20000000,"usage":{"text_words":5}}`), false)
		_ = readEvent(volcFinishConnection, "")
	}
}
