// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package admin

import (
	"context"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"net/http"
	"os"
	"strconv"
)

// requireCentralLogin 在两个集成开户入口同时生效，企业用户沿用既有流程。
func requireCentralLogin(c *gin.Context, external string) bool {
	if os.Getenv("SUB2API_UCENTER_ENABLED") == "1" && service.IsPortalPersonalAccount(external) {
		response.Forbidden(c, "个人账号请通过 统一账号授权开通")
		return true
	}
	return false
}

// CreatePersonalUser 在本地事务内建立已核验身份的普通用户。
func (h *ProvisioningHandler) CreatePersonalUser(ctx context.Context, external string) (*service.User, error) {
	if !service.IsPortalPersonalAccount(external) && !service.IsDirectMember(external) {
		return nil, service.ErrIdentityConflict
	}
	groups, e := h.adminService.GetAllGroups(ctx)
	if e != nil {
		return nil, e
	}
	in := service.CreateUserInput{ExternalID: external}
	for _, g := range groups {
		if g.Status == service.StatusActive && g.IsExclusive {
			in.AllowedGroups = append(in.AllowedGroups, g.ID)
		}
	}
	return createIntegrationAccount(ctx, h.adminService, in)
}

func LinkedAccount(platform *service.OpenPlatform) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !WorkMeshUCenterIntegration(c, platform) {
			response.Forbidden(c, "仅允许登记的 WorkMesh 集成")
			return
		}
		var in struct {
			External string `json:"external_id"`
			UID      string `json:"global_uid"`
			Number   string `json:"account_no"`
		}
		if c.ShouldBindJSON(&in) != nil || !service.IsPortalPersonalAccount(in.External) {
			response.BadRequest(c, "账号标识无效")
			return
		}
		id, email, e := platform.LinkedStationAccount(c.Request.Context(), in.External, in.UID, in.Number)
		if errors.Is(e, service.ErrIdentityConflict) {
			response.ErrorWithDetails(c, 409, "账号归属不一致", "UCENTER_IDENTITY_CONFLICT", nil)
			return
		}
		if e != nil {
			response.InternalError(c, "账号关联暂不可用")
			return
		}
		response.Success(c, gin.H{"id": id, "email": email})
	}
}

// PreprovisionUCenterAccount 为来源站已确认的全局身份预开模型账号。
func (h *ProvisioningHandler) PreprovisionUCenterAccount(platform *service.OpenPlatform) gin.HandlerFunc {
	return func(c *gin.Context) {
		if os.Getenv("SUB2API_UCENTER_PREPROVISION") != "1" || !WorkMeshUCenterIntegration(c, platform) {
			response.Forbidden(c, "仅允许登记的 WorkMesh 集成")
			return
		}
		var in struct {
			UID      string `json:"global_uid"`
			Account  string `json:"account_id"`
			Number   string `json:"account_no"`
			External string `json:"external_id"`
			Remote   int64  `json:"remote_user_id"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if c.ShouldBindJSON(&in) != nil || !validPreprovisionIdentity(in.UID, in.Account, in.Number, in.External, in.Remote) {
			response.BadRequest(c, "已核验的会员标识无效")
			return
		}
		id, err := platform.PreprovisionIdentity(c.Request.Context(), service.UCenterIdentity{UID: in.UID, Account: in.Account, Number: in.Number, External: in.External, Remote: in.Remote}, h.CreatePersonalUser)
		if errors.Is(err, service.ErrIdentityConflict) {
			response.ErrorWithDetails(c, http.StatusConflict, "个人模型账号映射需要核对", "UCENTER_IDENTITY_CONFLICT", nil)
			return
		}
		if err != nil {
			response.InternalError(c, "个人模型账号暂不可用")
			return
		}
		response.Success(c, gin.H{"id": id})
	}
}

func validPreprovisionIdentity(uid, account, number, external string, remote int64) bool {
	id, err := strconv.ParseInt(uid, 10, 64)
	centralID, centralErr := uuid.Parse(account)
	display, displayErr := strconv.ParseUint(number, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == uid &&
		centralErr == nil && centralID != uuid.Nil && centralID.String() == account &&
		displayErr == nil && display > 0 && len(number) == 10 && number[0] >= '0' && number[0] <= '9' &&
		service.IsPortalPersonalAccount(external) && len(external) <= 128 && remote >= 0
}

func WorkMeshUCenterIntegration(c *gin.Context, platform *service.OpenPlatform) bool {
	client := os.Getenv("UCENTER_WORKMESH_APP_ID")
	return os.Getenv("SUB2API_UCENTER_ENABLED") == "1" && platform != nil && client != "" &&
		isIntegrationRequest(c) && c.GetString(middleware.IntegrationAppIDContextKey) == client
}
