// Copyright (c) 2026 WorkMesh. 保留所有权利。
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/service/speech"
	"github.com/gin-gonic/gin"
)

func (h *OpenAIGatewayHandler) SpeechAdminAccounts(c *gin.Context) {
	ctx := c.Request.Context()
	if adminaccess.RestrictedFromContext(ctx) != nil {
		speechError(c, http.StatusForbidden, "SPEECH_FORBIDDEN")
		return
	}
	if c.Request.Method == http.MethodGet {
		if c.Query("match") == "true" {
			account, err := h.gatewayService.MatchSpeechAccount(ctx, c.Query("provider"), c.Query("kind"), c.Query("engine"))
			if err != nil {
				speechAdminAccountError(c, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"account": account})
			return
		}
		if bound := c.Query("ids"); bound != "" {
			parts := strings.Split(bound, ",")
			if len(parts) > speech.MaxSupplierAccounts {
				speechError(c, 400, "SPEECH_ACCOUNT_INVALID")
				return
			}
			ids := make([]int64, 0, len(parts))
			for _, part := range parts {
				id, err := strconv.ParseInt(part, 10, 64)
				if err != nil || id < 1 {
					speechError(c, 400, "SPEECH_ACCOUNT_INVALID")
					return
				}
				ids = append(ids, id)
			}
			items, err := h.gatewayService.SpeechBoundAccounts(ctx, ids)
			if err != nil {
				speechAdminAccountError(c, err)
				return
			}
			c.JSON(200, gin.H{"items": items, "hasMore": false})
			return
		}
		page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
		if err != nil {
			speechError(c, 400, "SPEECH_CREDENTIALS_INVALID")
			return
		}
		var engine []string
		if c.Query("candidates") == "true" {
			engine = []string{c.Query("engine")}
		}
		items, more, err := h.gatewayService.ListSpeechAccounts(ctx, c.Query("provider"), c.Query("kind"), c.Query("search"), page, c.Query("active") == "true", engine...)
		if err != nil {
			speechAdminAccountError(c, err)
			return
		}
		c.JSON(200, gin.H{"items": items, "hasMore": more})
		return
	}

	var id int64
	if c.Request.Method == http.MethodPut {
		var err error
		id, err = strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id < 1 {
			speechError(c, 400, "SPEECH_CREDENTIALS_INVALID")
			return
		}
	}
	var input service.SpeechAccountInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 12000)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		speechError(c, 400, "SPEECH_CREDENTIALS_INVALID")
		return
	}
	payload := struct {
		ID    int64
		Input service.SpeechAccountInput
	}{id, input}
	result, err := admin.ExecuteRequiredAdminIdempotent(c, "admin.speech.accounts.save", payload, func(ctx context.Context) (any, error) {
		return h.gatewayService.SaveSpeechAccount(ctx, id, input)
	})
	if err != nil {
		speechAdminAccountError(c, err)
		return
	}
	if result.Replayed {
		c.Header("X-Idempotency-Replayed", "true")
	}
	c.JSON(200, result.Data)
}

func speechAdminAccountError(c *gin.Context, err error) {
	if errors.Is(err, service.ErrSpeechCredentials) {
		speechError(c, 400, "SPEECH_CREDENTIALS_INVALID")
		return
	}
	if errors.Is(err, service.ErrSpeechAccountConflict) {
		speechError(c, http.StatusConflict, "SPEECH_ACCOUNT_CONFLICT")
		return
	}
	var apiErr *infraerrors.ApplicationError
	if errors.As(err, &apiErr) && apiErr.Code < 500 {
		response.ErrorFrom(c, err)
		return
	}
	speechError(c, 503, "SPEECH_CONFIG_UNAVAILABLE")
}
