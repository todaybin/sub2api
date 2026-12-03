package handler

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const (
	chatResponseCreditTimeout = 2 * time.Second
	maxChatUsageTailBytes     = 64 << 10
)

type chatResponseCreditWriter struct {
	gin.ResponseWriter
	payment *service.PointsPayment
	tail    []byte
	start   int
	end     int
	json    bool
}

func captureChatResponseCredit(c *gin.Context) *chatResponseCreditWriter {
	payment := service.PointsPaymentFromContext(c.Request.Context())
	if payment == nil {
		return nil
	}
	writer := &chatResponseCreditWriter{ResponseWriter: c.Writer, payment: payment}
	c.Writer = writer
	return writer
}

func (w *chatResponseCreditWriter) Written() bool {
	return len(w.tail) > 0 || w.ResponseWriter.Written()
}

func (w *chatResponseCreditWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *chatResponseCreditWriter) Size() int {
	if len(w.tail) == 0 {
		return w.ResponseWriter.Size()
	}
	return max(w.ResponseWriter.Size(), 0) + len(w.tail)
}

func (w *chatResponseCreditWriter) WriteString(data string) (int, error) {
	return w.Write([]byte(data))
}

func (w *chatResponseCreditWriter) Write(data []byte) (int, error) {
	contentType, _, _ := strings.Cut(w.Header().Get("Content-Type"), ";")
	if w.Status() != http.StatusOK {
		return w.ResponseWriter.Write(data)
	}
	switch contentType {
	case "application/json":
		if !w.Written() && gjson.GetBytes(data, "usage").IsObject() {
			w.json = true
			w.tail = bytes.Clone(data)
			w.end = len(data)
			return len(data), nil
		}
	case "text/event-stream":
		return w.writeStream(data)
	}
	return w.ResponseWriter.Write(data)
}

// 上游转发器按完整 SSE 行写入。正文即时透传，只保留用量行和末尾标记。
func (w *chatResponseCreditWriter) writeStream(data []byte) (int, error) {
	written := 0
	for len(data) > 0 {
		length := len(data)
		if newline := bytes.IndexByte(data, '\n'); newline >= 0 {
			length = newline + 1
		}
		line := data[:length]
		trimmed := bytes.TrimSpace(line)
		payload, isData := bytes.CutPrefix(trimmed, []byte("data:"))
		payload = bytes.TrimSpace(payload)
		isUsage := false
		if isData && bytes.HasPrefix(payload, []byte("{")) {
			parsed := gjson.ParseBytes(payload)
			isUsage = parsed.Get("usage").IsObject() && parsed.Get("choices.#").Int() == 0
			if !isUsage && parsed.Get("usage.credit").Exists() {
				line = joinChatCreditPayload(line, payload, nil)
			}
		}
		isDone := isData && bytes.Equal(payload, []byte("[DONE]"))
		keepTail := isDone || isUsage || len(w.tail) > 0 &&
			(len(trimmed) == 0 || bytes.HasPrefix(trimmed, []byte(":")))

		if len(w.tail) > 0 && (isUsage || !keepTail || len(w.tail)+len(line) > maxChatUsageTailBytes) {
			if err := w.writeTail(nil); err != nil {
				return written, err
			}
		}
		if keepTail && len(line) <= maxChatUsageTailBytes {
			if isUsage {
				w.start = bytes.Index(line, payload)
				w.end = w.start + len(payload)
			}
			w.tail = append(w.tail, line...)
		} else {
			if isUsage {
				line = joinChatCreditPayload(line, payload, nil)
			}
			n, err := w.ResponseWriter.Write(line)
			if err != nil {
				return written, err
			}
			if n != len(line) {
				return written, io.ErrShortWrite
			}
		}
		written += length
		data = data[length:]
	}
	return written, nil
}

func (w *chatResponseCreditWriter) billingFinished() {
	if w != nil {
		w.payment.CompleteResponseCredit()
	}
}

func (w *chatResponseCreditWriter) finish(ctx context.Context, billed bool) {
	if w == nil || len(w.tail) == 0 {
		return
	}
	var credit *float64
	if billed && w.end > 0 {
		wait, cancel := context.WithTimeout(ctx, chatResponseCreditTimeout)
		credit = w.payment.ResponseCredit(wait)
		cancel()
	}
	stream := !w.json
	if err := w.writeTail(credit); err == nil && stream {
		w.ResponseWriter.Flush()
	}
}

func (w *chatResponseCreditWriter) writeTail(credit *float64) error {
	data := w.tail
	if w.end > 0 {
		data = joinChatCreditPayload(data, data[w.start:w.end], credit)
	}
	if w.json {
		w.Header().Del("Content-Length")
	}
	w.tail, w.start, w.end, w.json = nil, 0, 0, false
	n, err := w.ResponseWriter.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}

func joinChatCreditPayload(data, payload []byte, credit *float64) []byte {
	var updated []byte
	var err error
	if credit != nil {
		updated, err = sjson.SetBytes(payload, "usage.credit", *credit)
	} else {
		if !gjson.GetBytes(payload, "usage.credit").Exists() {
			return data
		}
		updated, err = sjson.DeleteBytes(payload, "usage.credit")
	}
	if err != nil {
		return data
	}
	start := bytes.Index(data, payload)
	return bytes.Join([][]byte{data[:start], updated, data[start+len(payload):]}, nil)
}
