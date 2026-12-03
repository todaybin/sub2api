package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChatResponseCreditStream(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Header("Content-Type", "text/event-stream")
	writer := &chatResponseCreditWriter{ResponseWriter: c.Writer}

	body := "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n"
	usage := "data: {\"choices\":[],\"usage\":{\"total_tokens\":12,\"credit\":99}}\n"
	n, err := writer.WriteString(body + usage)
	require.NoError(t, err)
	require.Equal(t, len(body+usage), n)
	writer.Flush()
	require.Equal(t, body, recorder.Body.String())
	require.True(t, recorder.Flushed)

	for _, line := range []string{"\n", "data: [DONE]\n", "\n"} {
		_, err := writer.WriteString(line)
		require.NoError(t, err)
	}
	require.Equal(t, body, recorder.Body.String())

	settled := 0.0325
	require.NoError(t, writer.writeTail(&settled))
	frames := strings.Split(strings.TrimSuffix(recorder.Body.String(), "\n\n"), "\n\n")
	require.Len(t, frames, 3)
	usageResult := gjson.Parse(strings.TrimPrefix(frames[1], "data: "))
	require.Equal(t, settled, usageResult.Get("usage.credit").Float())
	require.Equal(t, int64(12), usageResult.Get("usage.total_tokens").Int())
	require.Equal(t, "data: [DONE]", frames[2])
}

func TestChatResponseCreditStreamFinishesWithoutSettlement(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Header("Content-Type", "text/event-stream")
	writer := &chatResponseCreditWriter{ResponseWriter: c.Writer}

	_, err := writer.WriteString("data: {\"choices\":[],\"usage\":{\"total_tokens\":12,\"credit\":99}}\r\n\r\ndata: [DONE]\r\n\r\n")
	require.NoError(t, err)
	writer.finish(context.Background(), false)
	require.Equal(t, "data: {\"choices\":[],\"usage\":{\"total_tokens\":12}}\r\n\r\ndata: [DONE]\r\n\r\n", recorder.Body.String())
}

func TestChatResponseCreditJSONReportsSettledZero(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body := `{"choices":[{"message":{"content":"hello"}}],"usage":{"total_tokens":12}}`
	c.Header("Content-Type", "application/json; charset=utf-8")
	c.Header("Content-Length", strconv.Itoa(len(body)))
	writer := &chatResponseCreditWriter{ResponseWriter: c.Writer}

	_, err := writer.WriteString(body)
	require.NoError(t, err)
	require.True(t, writer.Written())
	require.Equal(t, len(body), writer.Size())
	require.Empty(t, recorder.Body.String())

	var settled float64
	require.NoError(t, writer.writeTail(&settled))
	result := gjson.Parse(recorder.Body.String())
	require.Equal(t, gjson.Number, result.Get("usage.credit").Type)
	require.Zero(t, result.Get("usage.credit").Float())
	require.Equal(t, "hello", result.Get("choices.0.message.content").String())
	require.Empty(t, recorder.Header().Get("Content-Length"))
}

func TestChatResponseCreditLeavesErrorUnbuffered(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Header("Content-Type", "application/json")
	writer := &chatResponseCreditWriter{ResponseWriter: c.Writer}
	writer.WriteHeader(http.StatusBadGateway)

	body := `{"error":{"message":"upstream error"}}`
	_, err := writer.WriteString(body)
	require.NoError(t, err)
	require.Equal(t, http.StatusBadGateway, recorder.Code)
	require.Equal(t, body, recorder.Body.String())
}
