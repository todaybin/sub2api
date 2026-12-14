// Copyright (c) 2026 WorkMesh. 保留所有权利。
package speech

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"

	ws "github.com/coder/websocket"
)

type StreamingSynthesizer interface {
	StartSynthesis(context.Context, Model, Credentials, string) (SynthesisStream, error)
}

type SynthesisStream interface {
	Send(context.Context, string) error
	Finish(context.Context) error
	Receive(context.Context, func([]byte) error) (int64, error)
	Close() error
}

const maxSynthesisAudio = 64 << 20

type aliyunSynthesisStream struct {
	conn *ws.Conn
	id   string
}

type aliyunSynthesisEvent struct {
	Header struct {
		Event string
	}
}

func (a Aliyun) StartSynthesis(ctx context.Context, m Model, c Credentials, voice string) (SynthesisStream, error) {
	if c.APIKey == "" || m.UpstreamModel == "" || (c.WorkspaceID != "" && !ValidWorkspaceID(c.WorkspaceID)) {
		return nil, ErrUnavailable
	}
	headers := http.Header{"Authorization": {"Bearer " + c.APIKey}}
	if c.WorkspaceID != "" {
		headers.Set("X-DashScope-WorkSpace", c.WorkspaceID)
	}
	conn, response, err := ws.Dial(ctx, "wss://dashscope.aliyuncs.com/api-ws/v1/inference/", &ws.DialOptions{HTTPHeader: headers, HTTPClient: a.Client})
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, errors.New("ALIYUN_TTS_CONNECTION_FAILED")
	}
	conn.SetReadLimit(1 << 20)
	stream := &aliyunSynthesisStream{conn: conn, id: providerRequestID(ctx)}
	payload := map[string]any{
		"task_group": "audio", "task": "tts", "function": "SpeechSynthesizer", "model": m.UpstreamModel,
		"parameters": map[string]any{"text_type": "PlainText", "voice": voice, "format": "pcm", "sample_rate": 16000},
		"input":      map[string]any{},
	}
	if err = stream.command(ctx, "run-task", payload); err == nil {
		kind, data, readErr := conn.Read(ctx)
		var event aliyunSynthesisEvent
		if readErr == nil && kind == ws.MessageText && json.Unmarshal(data, &event) == nil && event.Header.Event == "task-started" {
			return stream, nil
		}
	}
	_ = stream.Close()
	return nil, errors.New("ALIYUN_TTS_START_FAILED")
}

func (s *aliyunSynthesisStream) command(ctx context.Context, action string, payload any) error {
	data, _ := json.Marshal(map[string]any{
		"header":  map[string]any{"action": action, "task_id": s.id, "streaming": "duplex"},
		"payload": payload,
	})
	return s.conn.Write(ctx, ws.MessageText, data)
}

func (s *aliyunSynthesisStream) Send(ctx context.Context, text string) error {
	return s.command(ctx, "continue-task", map[string]any{"input": map[string]string{"text": text}})
}

func (s *aliyunSynthesisStream) Finish(ctx context.Context) error {
	return s.command(ctx, "finish-task", map[string]any{"input": map[string]string{}})
}

func (s *aliyunSynthesisStream) Receive(ctx context.Context, emit func([]byte) error) (int64, error) {
	var size int
	for {
		kind, data, err := s.conn.Read(ctx)
		if err != nil {
			return 0, errors.New("ALIYUN_TTS_DISCONNECTED")
		}
		if kind == ws.MessageBinary {
			size += len(data)
			if size > maxSynthesisAudio {
				return 0, errors.New("TTS_OUTPUT_TOO_LARGE")
			}
			if err = emit(data); err != nil {
				return 0, err
			}
			continue
		}
		var event aliyunSynthesisEvent
		if json.Unmarshal(data, &event) != nil {
			return 0, errors.New("ALIYUN_TTS_RESPONSE_INVALID")
		}
		switch event.Header.Event {
		case "task-finished":
			return 0, nil // CosyVoice 使用已发送文本的字符计量。
		case "task-failed":
			return 0, errors.New("ALIYUN_TTS_FAILED")
		}
	}
}

func (s *aliyunSynthesisStream) Close() error { return s.conn.CloseNow() }

const (
	volcStartConnection   = 1
	volcFinishConnection  = 2
	volcConnectionStarted = 50
	volcConnectionFailed  = 51
	volcStartSession      = 100
	volcFinishSession     = 102
	volcSessionStarted    = 150
	volcSessionCanceled   = 151
	volcSessionFinished   = 152
	volcSessionFailed     = 153

	volcTaskRequest = 200
	volcTTSAudio    = 352
)

type volcSynthesisStream struct {
	conn            *ws.Conn
	id              string
	voice           string
	durationPricing bool
}

func (v Volcengine) StartSynthesis(ctx context.Context, m Model, c Credentials, voice string) (SynthesisStream, error) {
	if c.APIKey == "" || m.ResourceID == "" {
		return nil, ErrUnavailable
	}
	id := providerRequestID(ctx)
	headers := http.Header{
		"X-Api-Key": {c.APIKey}, "X-Api-Resource-Id": {m.ResourceID}, "X-Api-Connect-Id": {id},
		"X-Control-Require-Usage-Tokens-Return": {"*"},
	}
	conn, response, err := ws.Dial(ctx, "wss://openspeech.bytedance.com/api/v3/tts/bidirection", &ws.DialOptions{HTTPHeader: headers, HTTPClient: v.Client})
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, errors.New("VOLC_TTS_CONNECTION_FAILED")
	}
	conn.SetReadLimit(2 << 20)
	stream := &volcSynthesisStream{conn: conn, id: id, voice: voice, durationPricing: m.DurationPricing()}
	if err = stream.command(ctx, volcStartConnection, "", nil); err == nil {
		err = stream.expect(ctx, volcConnectionStarted, "")
	}
	if err == nil {
		err = stream.command(ctx, volcStartSession, id, stream.payload(volcStartSession, ""))
	}
	if err == nil {
		err = stream.expect(ctx, volcSessionStarted, id)
	}
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	return stream, nil
}

func (s *volcSynthesisStream) payload(event uint32, text string) map[string]any {
	params := map[string]any{"speaker": s.voice, "audio_params": map[string]any{"format": "pcm", "sample_rate": 16000}}
	if text != "" {
		params["text"] = text
	}
	return map[string]any{"event": event, "namespace": "BidirectionalTTS", "user": map[string]string{"uid": "workmesh"}, "req_params": params}
}

func (s *volcSynthesisStream) command(ctx context.Context, event uint32, id string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	body, _ := json.Marshal(payload)
	return s.conn.Write(ctx, ws.MessageBinary, encodeVolcSynthesisFrame(event, id, body))
}

func encodeVolcSynthesisFrame(event uint32, id string, body []byte) []byte {
	packet := binary.BigEndian.AppendUint32([]byte{0x11, 0x14, 0x10, 0}, event)
	if id != "" {
		packet = binary.BigEndian.AppendUint32(packet, uint32(len(id)))
		packet = append(packet, id...)
	}
	packet = binary.BigEndian.AppendUint32(packet, uint32(len(body)))
	return append(packet, body...)
}

type volcSynthesisEvent struct {
	id    string
	event uint32
	body  []byte
}

func decodeVolcSynthesisEvent(packet []byte) (volcSynthesisEvent, error) {
	var result volcSynthesisEvent
	invalid := errors.New("VOLC_TTS_RESPONSE_INVALID")
	if len(packet) < 8 || packet[0] != 0x11 || packet[2]&0xf != 0 {
		return result, invalid
	}
	kind := packet[1] >> 4
	if kind == 0xf {
		return result, errors.New("VOLC_TTS_UPSTREAM_FAILED")
	}
	if (kind != 9 && kind != 11) || packet[1]&0xf != 4 {
		return result, invalid
	}
	result.event = binary.BigEndian.Uint32(packet[4:8])
	packet = packet[8:]
	take := func() ([]byte, bool) {
		if len(packet) < 4 {
			return nil, false
		}
		length := int(binary.BigEndian.Uint32(packet[:4]))
		packet = packet[4:]
		if length < 0 || length > len(packet) {
			return nil, false
		}
		value := packet[:length]
		packet = packet[length:]
		return value, true
	}
	if result.event != volcConnectionFailed {
		id, ok := take()
		if !ok || len(id) > 256 {
			return result, invalid
		}
		result.id = string(id)
	}
	body, ok := take()
	if !ok || len(packet) != 0 {
		return result, invalid
	}
	result.body = body
	return result, nil
}

func (s *volcSynthesisStream) read(ctx context.Context) (volcSynthesisEvent, error) {
	kind, packet, err := s.conn.Read(ctx)
	if err != nil || kind != ws.MessageBinary {
		return volcSynthesisEvent{}, errors.New("VOLC_TTS_DISCONNECTED")
	}
	return decodeVolcSynthesisEvent(packet)
}

func (s *volcSynthesisStream) expect(ctx context.Context, expected uint32, id string) error {
	event, err := s.read(ctx)
	if err != nil {
		return err
	}
	if event.event != expected || (id != "" && event.id != id) {
		return errors.New("VOLC_TTS_START_FAILED")
	}
	return nil
}

func (s *volcSynthesisStream) Send(ctx context.Context, text string) error {
	return s.command(ctx, volcTaskRequest, s.id, s.payload(volcTaskRequest, text))
}

func (s *volcSynthesisStream) Finish(ctx context.Context) error {
	return s.command(ctx, volcFinishSession, s.id, nil)
}

func (s *volcSynthesisStream) Receive(ctx context.Context, emit func([]byte) error) (int64, error) {
	var size int
	for {
		event, err := s.read(ctx)
		if err != nil {
			return 0, err
		}
		if event.id != s.id {
			return 0, errors.New("VOLC_TTS_SESSION_MISMATCH")
		}
		switch event.event {
		case volcTTSAudio:
			size += len(event.body)
			if size > maxSynthesisAudio {
				return 0, errors.New("TTS_OUTPUT_TOO_LARGE")
			}
			if err = emit(event.body); err != nil {
				return 0, err
			}
		case volcSessionFinished:
			_ = s.command(ctx, volcFinishConnection, "", nil)
			units := volcSynthesisUsage(event.body)
			if units <= 0 && !s.durationPricing {
				return 0, errors.New("VOLC_TTS_USAGE_MISSING")
			}
			return units, nil
		case volcSessionCanceled, volcSessionFailed:
			return 0, errors.New("VOLC_TTS_UPSTREAM_FAILED")
		}
	}
}

func volcSynthesisUsage(body []byte) int64 {
	var result struct {
		TextWords int64 `json:"text_words"`
		Usage     struct {
			TextWords int64 `json:"text_words"`
		} `json:"usage"`
	}
	if json.Unmarshal(body, &result) != nil {
		return 0
	}
	return max(result.TextWords, result.Usage.TextWords)
}

func (s *volcSynthesisStream) Close() error { return s.conn.CloseNow() }

var _ StreamingSynthesizer = Aliyun{}
var _ StreamingSynthesizer = Volcengine{}
