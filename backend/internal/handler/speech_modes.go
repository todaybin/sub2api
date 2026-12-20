// Copyright (c) 2026 WorkMesh. 保留所有权利。
package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
	ws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
)

const speechMaxRecording = 60 * 32000

func (h *OpenAIGatewayHandler) redeemSpeechMode(c *gin.Context, kind, mode string) (*service.SpeechSessionRecord, service.SpeechStore, *service.APIKey) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || len(token) != 43 {
		speechError(c, 401, "SPEECH_TICKET_INVALID")
		return nil, nil, nil
	}
	store, err := h.gatewayService.SpeechStore()
	if err != nil {
		speechError(c, 503, "SPEECH_UNAVAILABLE")
		return nil, nil, nil
	}
	hash := sha256.Sum256([]byte(token))
	session, err := store.RedeemSpeechSession(c.Request.Context(), hex.EncodeToString(hash[:]), c.Param("id"), kind, mode)
	if err != nil {
		speechError(c, 403, "SPEECH_TICKET_INVALID")
		return nil, nil, nil
	}
	if session.OpenPlatform != nil {
		c.Request = c.Request.WithContext(service.WithOpenPlatformBilling(c.Request.Context(), *session.OpenPlatform))
	}
	key, err := h.speechSessionKey(c.Request.Context(), c, session)
	if err == nil {
		models, catalogErr := h.gatewayService.SpeechModels(c.Request.Context(), key)
		if catalogErr != nil {
			endSpeechMode(store, session.ID, false)
			speechError(c, 503, "SPEECH_UNAVAILABLE")
			return nil, nil, nil
		}
		for _, model := range models {
			if model.ID == session.Model.ID && model.Kind == kind && model.EffectiveMode() == mode && service.SpeechBillingGroup(key, model, session.GroupID) != nil {
				return session, store, key
			}
		}
	}
	endSpeechMode(store, session.ID, false)
	speechError(c, 403, "SPEECH_FORBIDDEN")
	return nil, nil, nil
}

func endSpeechMode(store service.SpeechStore, id string, complete bool) {
	state := "interrupted"
	if complete {
		state = "completed"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = store.EndSpeechSession(ctx, id, state)
}

// runSpeechMeter 在上游调用前预扣并登记请求，供应商确认结果后按实际用量结算。
func (h *OpenAIGatewayHandler) runSpeechMeter(ctx context.Context, store service.SpeechStore, session *service.SpeechSessionRecord, key *service.APIKey, limit float64, run func(context.Context) (float64, error)) error {
	return h.runSpeechMeterWithContext(ctx, ctx, store, session, key, limit, run)
}

func (h *OpenAIGatewayHandler) runSpeechMeterWithContext(ctx, upstreamCtx context.Context, store service.SpeechStore, session *service.SpeechSessionRecord, key *service.APIKey, limit float64, run func(context.Context) (float64, error)) error {
	payment, release, err := h.reserveSpeechPayment(ctx, key, session.Model, 0, limit)
	if err != nil {
		return err
	}
	reservation := "free"
	if payment != nil {
		reservation = payment.ID
	}
	id := session.ID + "_" + session.Model.Kind
	meter := &service.SpeechMeterRecord{
		ID: id, SessionID: session.ID, ReservationID: reservation, Unit: session.Model.MeterUnit(),
		State: "pending", SupplierState: "inflight", ProviderRequestID: speech.ProviderRequestID(id),
	}
	settled := false
	defer func() {
		if release == nil {
			return
		}
		if settled {
			release()
		} else {
			payment.StopRenewal()
		}
	}()
	if err = store.PutSpeechMeter(ctx, meter); err != nil {
		return fmt.Errorf("登记语音用量: %w", err)
	}
	quantity, err := run(speech.WithProviderRequestID(upstreamCtx, meter.ProviderRequestID))
	cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err != nil || quantity < 0 || (quantity == 0 && !session.Model.DurationPricing()) {
		meter.SupplierState = "unknown"
		_ = store.PutSpeechMeter(cleanup, meter)
		return errors.New("供应商语音用量待核对")
	}
	meter.SupplierState = "confirmed"
	meter.Quantity = quantity
	if err = store.PutSpeechMeter(cleanup, meter); err != nil {
		return fmt.Errorf("保存语音供应商用量: %w", err)
	}
	if quantity == 0 {
		meter.State = "released"
		err = store.PutSpeechMeter(cleanup, meter)
	} else {
		err = h.settleSpeechMeter(cleanup, store, session.Model, key, meter, payment, 0)
	}
	settled = err == nil
	return err
}

var errSpeechFunds = errors.New("语音积分不足")

func (h *OpenAIGatewayHandler) reserveSpeechPayment(ctx context.Context, key *service.APIKey, model speech.Model, prior, estimate float64) (*service.PointsPayment, func(), error) {
	reserve := h.billingCacheService.ReservePointsPayment
	var amount float64
	var err error
	if model.DurationPricing() {
		amount, err = model.DurationPoints(prior, estimate)
		reserve = h.billingCacheService.ReserveSpeechPointsPayment
	} else {
		amount, err = model.Cost(estimate)
	}
	if err != nil || amount == 0 {
		return nil, nil, err
	}
	if err = h.billingCacheService.CheckBillingEligibility(ctx, key.User, key, key.Group, nil, ""); err != nil {
		return nil, nil, errSpeechFunds
	}
	paymentCtx, release, selected, err := reserve(ctx, key, amount)
	if err != nil || !selected {
		return nil, nil, errSpeechFunds
	}
	return service.PointsPaymentFromContext(paymentCtx), release, nil
}

func (h *OpenAIGatewayHandler) settleSpeechMeter(ctx context.Context, store service.SpeechStore, model speech.Model, key *service.APIKey, meter *service.SpeechMeterRecord, payment *service.PointsPayment, prior float64) error {
	if payment == nil {
		meter.State = "settled"
		return store.PutSpeechMeter(ctx, meter)
	}
	if err := meter.SetBillingCommand(model, key.ID, key.User.ID, key.Group.ID, payment.Rate, prior); err != nil {
		return err
	}
	return h.gatewayService.SpeechSettle(ctx, meter, meter.Command)
}

func speechSynthesisEstimate(model speech.Model, characters int64) float64 {
	if model.DurationPricing() {
		return 60
	}
	return float64(characters)
}

// speechSynthesisUsage 统计上游的完整音频样本，原有字符价格快照使用供应商字符用量。
func speechSynthesisUsage(model speech.Model, bytes, characters int64, err error) (float64, error) {
	if err != nil {
		return 0, err
	}
	if !model.DurationPricing() {
		return float64(characters), nil
	}
	if bytes < 0 || bytes%2 != 0 {
		return 0, errors.New("合成 PCM 样本不完整")
	}
	return float64(bytes) / 32000, nil
}

func (h *OpenAIGatewayHandler) SpeechTranscription(c *gin.Context) {
	if token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer "); !ok || len(token) != 43 {
		speechError(c, 401, "SPEECH_TICKET_INVALID")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, speechMaxRecording)
	pcm, err := io.ReadAll(c.Request.Body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		speechError(c, 413, "SPEECH_PCM_TOO_LARGE")
		return
	}
	if err != nil || len(pcm) == 0 || len(pcm)%2 != 0 {
		speechError(c, 400, "SPEECH_PCM_INVALID")
		return
	}
	session, store, key := h.redeemSpeechMode(c, "asr", speech.ModeSingle)
	if session == nil {
		return
	}
	complete := false
	defer func() { endSpeechMode(store, session.ID, complete) }()
	adapter, credentials, err := h.gatewayService.SpeechAdapter(c.Request.Context(), session.Model)
	if err != nil {
		speechError(c, 503, "SPEECH_PROVIDER_UNAVAILABLE")
		return
	}
	release, err := h.speechSlots(c, key, session.Model.AccountID, credentials.MaxConcurrency)
	if err != nil {
		speechError(c, 429, "SPEECH_CONCURRENCY_LIMIT")
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()
	var mutex sync.Mutex
	final := make([]speech.Segment, 0)
	indexes := make(map[string]int)
	quantity := float64(len(pcm)) / 32000
	err = h.runSpeechMeter(ctx, store, session, key, quantity, func(ctx context.Context) (float64, error) {
		upstream, err := adapter.StartASR(ctx, session.Model, credentials, session.Language, func(segment speech.Segment) error {
			if !segment.Final {
				return nil
			}
			mutex.Lock()
			defer mutex.Unlock()
			if index, ok := indexes[segment.ID]; ok && segment.ID != "" {
				final[index] = segment
			} else {
				if len(final) >= 512 {
					return errors.New("语音识别结果超出段数限制")
				}
				indexes[segment.ID] = len(final)
				final = append(final, segment)
			}
			return nil
		})
		if err != nil {
			return 0, err
		}
		defer func() { _ = upstream.Close() }()
		for offset := 0; offset < len(pcm); offset += 6400 {
			if err := upstream.Send(ctx, pcm[offset:min(offset+6400, len(pcm))]); err != nil {
				return 0, err
			}
		}
		if err := upstream.Finish(ctx); err != nil {
			return 0, err
		}
		return quantity, nil
	})
	if err != nil {
		if errors.Is(err, errSpeechFunds) {
			speechError(c, 402, "INSUFFICIENT_POINTS")
		} else {
			speechError(c, 502, "SPEECH_TRANSCRIPTION_FAILED")
		}
		return
	}
	complete = true
	parts := make([]string, 0, len(final))
	for _, segment := range final {
		parts = append(parts, segment.Text)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, gin.H{"text": strings.Join(parts, " "), "segments": final})
}

type speechSynthesisFrame struct {
	Type          string `json:"type"`
	Text          string `json:"text,omitempty"`
	Voice         string `json:"voice,omitempty"`
	MaxCharacters int64  `json:"maxCharacters,omitempty"`
	Sequence      int    `json:"sequence,omitempty"`
}

func readSynthesisFrame(ctx context.Context, conn *ws.Conn) (speechSynthesisFrame, error) {
	var frame speechSynthesisFrame
	kind, body, err := conn.Read(ctx)
	if err != nil {
		return frame, err
	}
	if kind != ws.MessageText {
		return frame, errors.New("合成帧必须为 JSON 文本")
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&frame); err != nil {
		return frame, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return frame, errors.New("合成帧包含多余数据")
	}
	return frame, nil
}

func (h *OpenAIGatewayHandler) SpeechSynthesisStream(c *gin.Context) {
	session, store, key := h.redeemSpeechMode(c, "tts", speech.ModeRealtime)
	if session == nil {
		return
	}
	complete := false
	defer func() { endSpeechMode(store, session.ID, complete) }()
	adapter, credentials, err := h.gatewayService.SpeechAdapter(c.Request.Context(), session.Model)
	streaming, ok := adapter.(speech.StreamingSynthesizer)
	if err != nil || !ok {
		speechError(c, 503, "SPEECH_PROVIDER_UNAVAILABLE")
		return
	}
	release, err := h.speechSlots(c, key, session.Model.AccountID, credentials.MaxConcurrency)
	if err != nil {
		speechError(c, 429, "SPEECH_CONCURRENCY_LIMIT")
		return
	}
	defer release()
	conn, err := ws.Accept(c.Writer, c.Request, &ws.AcceptOptions{})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(24000)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 110*time.Second)
	defer cancel()
	emit := func(kind ws.MessageType, data []byte) error {
		writeCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		return conn.Write(writeCtx, kind, data)
	}
	startCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	start, err := readSynthesisFrame(startCtx, conn)
	stop()
	if err != nil || start.Type != "start" || start.Text != "" || start.Sequence != 0 || start.MaxCharacters < 1 || start.MaxCharacters > 16000 || !speechVoiceAllowed(session.Model, start.Voice) {
		_ = emit(ws.MessageText, []byte(`{"type":"error","code":"SPEECH_INPUT_INVALID"}`))
		return
	}
	supplierCtx, cancelSupplier := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 110*time.Second)
	defer cancelSupplier()
	err = h.runSpeechMeterWithContext(ctx, supplierCtx, store, session, key, speechSynthesisEstimate(session.Model, start.MaxCharacters), func(ctx context.Context) (float64, error) {
		upstream, err := streaming.StartSynthesis(ctx, session.Model, credentials, start.Voice)
		if err != nil {
			return 0, err
		}
		defer func() { _ = upstream.Close() }()
		return streamSpeechSynthesis(ctx, conn, upstream, session.Model, start.MaxCharacters, emit)
	})
	if err != nil {
		code := "SPEECH_SYNTHESIS_FAILED"
		if errors.Is(err, errSpeechFunds) {
			code = "INSUFFICIENT_POINTS"
		}
		raw, _ := json.Marshal(gin.H{"type": "error", "code": code})
		_ = emit(ws.MessageText, raw)
		return
	}
	complete = true
	_ = emit(ws.MessageText, []byte(`{"type":"completed"}`))
	_ = conn.Close(ws.StatusNormalClosure, "")
}

func speechVoiceAllowed(model speech.Model, voice string) bool {
	for _, allowed := range model.Voices {
		if voice == allowed {
			return true
		}
	}
	return false
}

func streamSpeechSynthesis(ctx context.Context, conn *ws.Conn, upstream speech.SynthesisStream, model speech.Model, limit int64, emit func(ws.MessageType, []byte) error) (float64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type receipt struct {
		units int64
		bytes int64
		err   error
	}
	received := make(chan receipt, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		var bytes int64
		output := speechSynthesisSink(ctx, func(data []byte) error { return emit(ws.MessageBinary, data) })
		units, err := upstream.Receive(ctx, func(data []byte) error {
			bytes += int64(len(data))
			return output(data)
		})
		received <- receipt{units, bytes, err}
		if err != nil {
			cancel()
		}
	}()
	// 输入异常时终止读取并回收上游读取 goroutine。
	defer func() { cancel(); <-finished }()
	if err := emit(ws.MessageText, []byte(`{"type":"ready","sampleRate":16000}`)); err != nil {
		return 0, err
	}
	var units int64
	for sequence := 0; ; sequence++ {
		frame, err := readSynthesisFrame(ctx, conn)
		if err != nil {
			if model.DurationPricing() && units > 0 && ctx.Err() == nil && upstream.Finish(ctx) == nil {
				result := <-received
				return speechSynthesisUsage(model, result.bytes, result.units, result.err)
			}
			return 0, err
		}
		if frame.Voice != "" || frame.MaxCharacters != 0 {
			return 0, errors.New("合成会话参数仅允许在开始帧中设置")
		}
		if frame.Type == "finish" && frame.Text == "" && units > 0 {
			if err := upstream.Finish(ctx); err != nil {
				return 0, err
			}
			result := <-received
			if result.err != nil {
				return 0, result.err
			}
			if result.units == 0 {
				result.units = units
			}
			return speechSynthesisUsage(model, result.bytes, result.units, result.err)
		}
		count, err := speech.AliyunCharacters(frame.Text)
		if err != nil || frame.Type != "text" || frame.Sequence != sequence || count == 0 || count > limit-units {
			return 0, errors.New("合成文本超出额度或顺序无效")
		}
		if err := upstream.Send(ctx, frame.Text); err != nil {
			return 0, err
		}
		units += count
	}
}
