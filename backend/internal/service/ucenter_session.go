// 版权所有 (c) 2026 WorkMesh。保留所有权利。
package service

import (
	"context"
	"github.com/google/uuid"
	"strings"
	"time"
)

type ucFamilyContext struct{}

func WithUCSession(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ucFamilyContext{}, id)
}
func UCSession(ctx context.Context) string { v, _ := ctx.Value(ucFamilyContext{}).(string); return v }
func (s *OpenPlatform) BeginUCSession(ctx context.Context, id int64, grant, sid string) (string, error) {
	family := "uc" + strings.ReplaceAll(uuid.NewString(), "-", "")[2:]
	_, err := s.db.ExecContext(ctx, "INSERT INTO ucenter_login_sessions(family,user_id,grant_id,session_id) VALUES($1,$2,$3,$4)", family, id, grant, sid)
	return family, err
}
func (s *OpenPlatform) RevokeUCOrigin(ctx context.Context, kind, origin string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO ucenter_revocations(kind,origin) VALUES($1,$2) ON CONFLICT DO NOTHING", kind, origin)
	return err
}
func (s *OpenPlatform) ActiveUCSession(ctx context.Context, id int64, family string) bool {
	if !strings.HasPrefix(family, "uc") || s == nil || s.db == nil {
		return false
	}
	var ok bool
	e := openPlatformOne(ctx, s.db, `SELECT EXISTS(SELECT 1 FROM ucenter_login_sessions s JOIN ucenter_user_links l ON l.user_id=s.user_id JOIN users u ON u.id=s.user_id AND u.status='active' AND u.role='user' AND u.deleted_at IS NULL AND u.external_id=l.external_id
 WHERE l.status='active' AND s.user_id=$1 AND family=$2
 AND NOT EXISTS(SELECT 1 FROM ucenter_revocations WHERE (kind='grant.revoked' AND origin=s.grant_id) OR (kind='session.revoked' AND origin=s.session_id)))`, []any{id, family}, &ok)
	return e == nil && ok
}
func (s *AuthService) checkUCSession(id int64, family string) bool {
	if !strings.HasPrefix(family, "uc") {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return NewOpenPlatform(s.entClient).ActiveUCSession(ctx, id, family)
}
