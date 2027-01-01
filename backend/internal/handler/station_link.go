// 版权所有 (c) 2027 成都众联思索科技有限公司，保留所有权利。
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type stationInput struct {
	Ticket   string `json:"ticket"`
	Request  string `json:"request_id"`
	External string `json:"external_id"`
	UID      string `json:"global_uid"`
	Number   string `json:"account_no"`
	Remote   int64  `json:"remote_user_id"`
}
type stationMember struct {
	ucMember
	Request string `json:"request_id"`
	Source  string `json:"source_member_id"`
}

func (in stationInput) matches(m stationMember) bool {
	return len(in.Request) == 43 && in.Request == m.Request && in.UID == m.UID && in.Number == m.Number && validUCUUID(m.Account) &&
		service.IsPortalPersonalAccount(in.External) && strings.HasSuffix(in.External, ":user:"+m.Source) &&
		((m.Status == "linked" && validUCUUID(m.Link) && m.External != "") || (m.Status == "not_linked" && m.Link == "" && m.External == ""))
}
func (in stationInput) resolve(ctx context.Context, token string, l *service.UCenterLink) (stationMember, error) {
	body := map[string]string{"request_id": in.Request, "ticket": in.Ticket}
	op := in.Request
	if l != nil {
		op = l.Operation
		body["external_member_id"] = strconv.FormatInt(l.User, 10)
	}
	raw, err := json.Marshal(body)
	var out struct {
		Code int
		Data stationMember
	}
	if err != nil {
		return out.Data, err
	}
	err = ucRequest(ctx, "POST", "/ucenter/api/v1/members/station-link/resolve", token, "", op, url.Values{"biz_content": {string(raw)}}, &out)
	if err != nil {
		return out.Data, err
	}
	if out.Code != 200 || !in.matches(out.Data) || l != nil && (out.Data.Status != "linked" || out.Data.External != body["external_member_id"]) {
		return out.Data, service.ErrIdentityConflict
	}
	return out.Data, nil
}

// StationLink 仅为已登录分站用户关联模型账号，不签发登录会话或个人密钥。
func (h *Handlers) StationLink(c *gin.Context) {
	p := h.Payment.Platform()
	if !admin.WorkMeshUCenterIntegration(c, p) || ucID() != "100005" || os.Getenv("SUB2API_UCENTER_MODE") != "production" {
		response.Forbidden(c, "仅限指定分站")
		return
	}
	var in stationInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ShouldBindJSON(&in) != nil || len(in.Ticket) != 43 || len(in.Request) != 43 || !service.IsPortalPersonalAccount(in.External) || in.Remote < 0 || len(in.Number) != 10 {
		response.BadRequest(c, "分站关联请求无效")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	id, err := h.linkStationMember(ctx, p, in)
	if errors.Is(err, service.ErrIdentityConflict) {
		response.ErrorWithDetails(c, 409, "模型账号归属不一致", "UCENTER_IDENTITY_CONFLICT", nil)
		return
	}
	if err != nil || id <= 0 {
		response.ErrorWithDetails(c, 503, "账号关联暂不可用", "STATION_UNAVAILABLE", nil)
		return
	}
	response.Success(c, gin.H{"id": id})
}

func (h *Handlers) linkStationMember(ctx context.Context, p *service.OpenPlatform, in stationInput) (int64, error) {
	app, err := ucToken(ctx, url.Values{"grant_type": {"client_credentials"}, "scope": {"member.link.write"}})
	if err != nil {
		return 0, err
	}
	m, err := in.resolve(ctx, app.AccessToken, nil)
	if err != nil {
		return 0, err
	}
	i := service.UCenterIdentity{UID: m.UID, Number: m.Number, Account: m.Account, Receipt: m.Link, External: in.External, Remote: in.Remote}
	l, err := p.ReserveAuthorizedIdentity(ctx, i, m.External, h.Admin.Provisioning.CreatePersonalUser)
	if err != nil {
		return 0, err
	}
	if m.Status == "not_linked" {
		m, err = in.resolve(ctx, app.AccessToken, &l)
		if err != nil {
			return 0, err
		}
	}
	if m.Account != i.Account || m.External != strconv.FormatInt(l.User, 10) || l.External != i.External || l.Link != "" && l.Link != m.Link {
		return 0, service.ErrIdentityConflict
	}
	if err = p.ActivateIdentity(ctx, i, l, m.Link); err != nil {
		return 0, err
	}
	return l.User, nil
}
