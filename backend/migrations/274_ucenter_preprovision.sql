-- 旧版关联记录已经由授权回调创建。新预开户记录在用户同意前保持 false。
ALTER TABLE ucenter_user_links ADD COLUMN authorization_started boolean NOT NULL DEFAULT true;
COMMENT ON COLUMN ucenter_user_links.authorization_started IS '是否已收到目标站的本次用户授权确认';
COMMENT ON COLUMN ucenter_user_links.user_id IS '已登记的 Sub2API 用户，待中心确认前绑定保持 pending';
