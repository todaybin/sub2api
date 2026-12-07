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
	chatResponseCreditTimeout  = 2 * time.Second
	maxChatUsageTailBytes      = 64 << 10
	maxResponsesUsageTailBytes = 2 << 20
)

type chatResponseCreditWriter struct {
	gin.ResponseWriter
	payment   *service.PointsPayment
	tail      []byte
	partial   []byte
	skipLine  bool
	start     int
	end       int
	json      bool
	responses bool
}

func captureChatResponseCredit(c *gin.Context) *chatResponseCreditWriter {
	return captureModelResponseCredit(c, false)
}

func captureModelResponseCredit(c *gin.Context, responses bool) *chatResponseCreditWriter {
	payment := service.PointsPaymentFromContext(c.Request.Context())
	if payment == nil {
		return nil
	}
	writer := &chatResponseCreditWriter{ResponseWriter: c.Writer, payment: payment, responses: responses}
	c.Writer = writer
	return writer
}

func (w *chatResponseCreditWriter) Written() bool {
	return len(w.tail)+len(w.partial) > 0 || w.ResponseWriter.Written()
}

func (w *chatResponseCreditWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *chatResponseCreditWriter) Size() int {
	if len(w.tail)+len(w.partial) == 0 {
		return w.ResponseWriter.Size()
	}
	return max(w.ResponseWriter.Size(), 0) + len(w.tail) + len(w.partial)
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

// 转发器可能在缓冲区边界拆分 SSE 行。完整正文行即时透传，只保留用量行和末尾标记。
func (w *chatResponseCreditWriter) writeStream(data []byte) (int, error) {
	written := 0
	limit := maxChatUsageTailBytes
	creditPath := "usage.credit"
	if w.responses {
		limit = maxResponsesUsageTailBytes
		creditPath = "response.usage.credit"
	}
	for len(data) > 0 {
		length := len(data)
		if newline := bytes.IndexByte(data, '\n'); newline >= 0 {
			length = newline + 1
		}
		line := data[:length]
		written += length
		data = data[length:]
		complete := line[len(line)-1] == '\n'
		if w.skipLine || len(w.partial)+len(line) > limit {
			if err := w.writeTail(nil); err != nil {
				return written - length, err
			}
			if len(w.partial) > 0 {
				if _, err := w.ResponseWriter.Write(w.partial); err != nil {
					return written - length, err
				}
				w.partial = nil
			}
			if _, err := w.ResponseWriter.Write(line); err != nil {
				return written - length, err
			}
			w.skipLine = !complete
			continue
		}
		if !complete {
			w.partial = append(w.partial, line...)
			continue
		}
		if len(w.partial) > 0 {
			line = append(w.partial, line...)
			w.partial = nil
		}
		trimmed := bytes.TrimSpace(line)
		payload, isData := bytes.CutPrefix(trimmed, []byte("data:"))
		payload = bytes.TrimSpace(payload)
		isUsage := false
		if isData && bytes.HasPrefix(payload, []byte("{")) {
			parsed := gjson.ParseBytes(payload)
			isUsage = parsed.Get("usage").IsObject() && parsed.Get("choices.#").Int() == 0
			if w.responses {
				isUsage = parsed.Get("type").String() == "response.completed" && parsed.Get("response.usage").IsObject()
			}
			if !isUsage && parsed.Get(creditPath).Exists() {
				line = joinCreditPayload(line, payload, creditPath, nil)
			}
		}
		isDone := isData && bytes.Equal(payload, []byte("[DONE]"))
		keepTail := isDone || isUsage || len(w.tail) > 0 &&
			(len(trimmed) == 0 || bytes.HasPrefix(trimmed, []byte(":")))

		if len(w.tail) > 0 && (isUsage || !keepTail || len(w.tail)+len(line) > limit) {
			if err := w.writeTail(nil); err != nil {
				return written - length, err
			}
		}
		if keepTail && len(line) <= limit {
			if isUsage {
				w.start = bytes.Index(line, payload)
				w.end = w.start + len(payload)
			}
			w.tail = append(w.tail, line...)
		} else {
			if isUsage {
				line = joinCreditPayload(line, payload, creditPath, nil)
			}
			n, err := w.ResponseWriter.Write(line)
			if err != nil {
				return written - length, err
			}
			if n != len(line) {
				return written - length, io.ErrShortWrite
			}
		}
	}
	return written, nil
}

func (w *chatResponseCreditWriter) billingFinished() {
	if w != nil {
		w.payment.CompleteResponseCredit()
	}
}

func (w *chatResponseCreditWriter) finish(ctx context.Context, billed bool) {
	if w == nil || len(w.tail)+len(w.partial) == 0 {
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
		if len(w.partial) > 0 {
			_, _ = w.ResponseWriter.Write(w.partial)
			w.partial = nil
		}
		w.Flush()
	}
}

func (w *chatResponseCreditWriter) writeTail(credit *float64) error {
	if len(w.tail) == 0 {
		return nil
	}
	data := w.tail
	if w.end > 0 {
		path := "usage.credit"
		if w.responses && !w.json {
			path = "response.usage.credit"
		}
		data = joinCreditPayload(data, data[w.start:w.end], path, credit)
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

func joinCreditPayload(data, payload []byte, path string, credit *float64) []byte {
	var updated []byte
	var err error
	if credit != nil {
		updated, err = sjson.SetBytes(payload, path, *credit)
	} else {
		if !gjson.GetBytes(payload, path).Exists() {
			return data
		}
		updated, err = sjson.DeleteBytes(payload, path)
	}
	if err != nil {
		return data
	}
	start := bytes.Index(data, payload)
	return bytes.Join([][]byte{data[:start], updated, data[start+len(payload):]}, nil)
}
