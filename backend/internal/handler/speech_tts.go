// Copyright (c) 2026 WorkMesh. 保留所有权利。
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
	"github.com/gin-gonic/gin"
	"net/http"
	"time"
	"unicode/utf8"
)

func (h *OpenAIGatewayHandler) SpeechSynthesis(c *gin.Context) {
	session, store, key := h.redeemSpeechMode(c, "tts", speech.ModeSingle)
	if session == nil {
		return
	}
	complete := false
	defer func() { endSpeechMode(store, session.ID, complete) }()

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 96000)
	var input struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !utf8.ValidString(input.Text) || len(input.Text) == 0 || len(input.Text) > 64000 {
		speechError(c, 400, "TTS_TEXT_INVALID")
		return
	}
	voiceAllowed := false
	for _, v := range session.Model.Voices {
		if v == input.Voice {
			voiceAllowed = true
		}
	}
	if !voiceAllowed {
		speechError(c, 400, "TTS_VOICE_INVALID")
		return
	}
	adapter, credentials, err := h.gatewayService.SpeechAdapter(c.Request.Context(), session.Model)
	if err != nil {
		speechError(c, 503, "SPEECH_PROVIDER_UNAVAILABLE")
		return
	}
	slots, e := h.speechSlots(c, key, session.Model.AccountID, credentials.MaxConcurrency)
	if e != nil {
		speechError(c, 429, "SPEECH_CONCURRENCY_LIMIT")
		return
	}
	defer slots()
	units, _ := speech.AliyunCharacters(input.Text)
	c.Header("Content-Type", "audio/pcm")
	c.Header("Cache-Control", "no-store")
	c.Header("Trailer", "X-Speech-State")
	c.Header("X-Speech-Sample-Rate", "16000")
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 110*time.Second)
	defer cancel()
	err = h.runSpeechMeterWithContext(c.Request.Context(), ctx, store, session, key, speechSynthesisEstimate(session.Model, units), func(ctx context.Context) (float64, error) {
		output := speechSynthesisSink(c.Request.Context(), func(data []byte) error {
			if _, err := c.Writer.Write(data); err != nil {
				return err
			}
			c.Writer.Flush()
			return nil
		})
		var bytes int64
		quantity, err := adapter.Synthesize(ctx, session.Model, credentials, input.Text, input.Voice, func(data []byte) error {
			bytes += int64(len(data))
			return output(data)
		})
		return speechSynthesisUsage(session.Model, bytes, quantity, err)
	})
	complete = err == nil
	state := "interrupted"
	if complete {
		state = "completed"
	}
	c.Header("X-Speech-State", state)
	if !c.Writer.Written() {
		c.Writer.Header().Del("Content-Type")
		if errors.Is(err, errSpeechFunds) {
			speechError(c, 402, "INSUFFICIENT_POINTS")
		} else if err != nil {
			speechError(c, 502, "SPEECH_SYNTHESIS_FAILED")
		} else {
			c.Status(http.StatusNoContent)
		}
	}
}

// 已准入的合成请求继续读取最终用量；播放端断开不能让已消费的云端请求绕过计费。
// 丢弃后续音频但不保存正文或音频，供应商调用仍受原来的 110 秒超时约束。
func speechSynthesisSink(ctx context.Context, send func([]byte) error) func([]byte) error {
	closed := false
	return func(data []byte) error {
		if closed || ctx.Err() != nil {
			return nil
		}
		if send(data) != nil {
			closed = true
		}
		return nil
	}
}
