// Copyright (c) 2026 WorkMesh. 保留所有权利。
package speech

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	ws "github.com/coder/websocket"
)

type dashScopeASR struct{ *aliyunASR }

func (a Aliyun) startDashScopeASR(ctx context.Context, model Model, credentials Credentials, emit func(Segment) error) (ASR, error) {
	if credentials.APIKey == "" || !ValidWorkspaceID(credentials.WorkspaceID) || model.Region != "cn-beijing" {
		return nil, ErrUnavailable
	}
	endpoint := "wss://" + credentials.WorkspaceID + ".cn-beijing.maas.aliyuncs.com/api-ws/v1/inference"
	headers := http.Header{"Authorization": {"Bearer " + credentials.APIKey}, "X-DashScope-WorkSpace": {credentials.WorkspaceID}}
	startCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	conn, response, err := ws.Dial(startCtx, endpoint, &ws.DialOptions{HTTPHeader: headers, HTTPClient: a.client()})
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, fmt.Errorf("ALIYUN_ASR_CONNECTION_FAILED")
	}
	conn.SetReadLimit(256000)
	stream := &dashScopeASR{&aliyunASR{conn: conn, ctx: ctx, task: providerRequestID(ctx), done: make(chan error, 1)}}
	ready := make(chan error, 1)
	go stream.receive(ready, emit)
	payload := map[string]any{
		"task_group": "audio", "task": "asr", "function": "recognition", "model": model.UpstreamModel,
		"parameters": map[string]any{"format": "pcm", "sample_rate": 16000}, "input": map[string]any{},
	}
	if err = stream.taskCommand(startCtx, "run-task", payload); err == nil {
		select {
		case err = <-ready:
		case <-startCtx.Done():
			err = fmt.Errorf("ALIYUN_ASR_START_TIMEOUT")
		}
	}
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	return stream, nil
}

func (s *dashScopeASR) taskCommand(ctx context.Context, action string, payload any) error {
	raw, err := json.Marshal(map[string]any{"header": map[string]any{"action": action, "task_id": s.task, "streaming": "duplex"}, "payload": payload})
	if err != nil {
		return err
	}
	return s.conn.Write(ctx, ws.MessageText, raw)
}

func (s *dashScopeASR) receive(ready chan<- error, emit func(Segment) error) {
	started := false
	var failure error
	defer func() {
		s.mu.Lock()
		s.err = failure
		s.mu.Unlock()
		if !started {
			ready <- failure
		}
		s.done <- failure
	}()
	for {
		kind, raw, err := s.conn.Read(s.ctx)
		if err != nil {
			failure = fmt.Errorf("ALIYUN_ASR_DISCONNECTED")
			return
		}
		var event struct {
			Header struct {
				Event  string
				TaskID string `json:"task_id"`
			}
			Payload struct {
				Output struct {
					Sentence struct {
						ID    int64  `json:"sentence_id"`
						Begin int64  `json:"begin_time"`
						End   *int64 `json:"end_time"`
						Text  string `json:"text"`
						Final bool   `json:"sentence_end"`
					}
				}
			}
		}
		if kind != ws.MessageText || json.Unmarshal(raw, &event) != nil || event.Header.TaskID != s.task {
			failure = fmt.Errorf("ALIYUN_ASR_RESPONSE_INVALID")
			return
		}
		switch event.Header.Event {
		case "task-started":
			if started {
				failure = fmt.Errorf("ALIYUN_ASR_RESPONSE_INVALID")
				return
			}
			started = true
			ready <- nil
		case "result-generated":
			if !started {
				failure = fmt.Errorf("ALIYUN_ASR_RESPONSE_INVALID")
				return
			}
			sentence := event.Payload.Output.Sentence
			if sentence.Text == "" {
				continue
			}
			end := sentence.Begin
			if sentence.End != nil {
				end = *sentence.End
			}
			if err = emit(Segment{ID: fmt.Sprintf("%010d", sentence.ID), StartMS: sentence.Begin, EndMS: end, Text: sentence.Text, Final: sentence.Final}); err != nil {
				failure = err
				return
			}
		case "task-finished":
			if !started {
				failure = fmt.Errorf("ALIYUN_ASR_RESPONSE_INVALID")
			}
			return
		case "task-failed":
			failure = fmt.Errorf("ALIYUN_ASR_FAILED")
			return
		}
	}
}

func (s *dashScopeASR) Finish(ctx context.Context) error {
	if err := s.taskCommand(ctx, "finish-task", map[string]any{"input": map[string]any{}}); err != nil {
		return err
	}
	select {
	case err := <-s.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
