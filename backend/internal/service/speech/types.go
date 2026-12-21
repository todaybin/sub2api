// Copyright (c) 2026 WorkMesh. 保留所有权利。
package speech

import (
	"context"
	"errors"
	"fmt"
	"github.com/shopspring/decimal"
	"math"
	"unicode"
	"unicode/utf8"
)

var ErrUnavailable = errors.New("SPEECH_UNAVAILABLE")

const (
	ModeRealtime = "realtime"
	ModeSingle   = "single"
)

type Model struct {
	Engine                 string   `json:"engine,omitempty"`
	Default                bool     `json:"default,omitempty"`
	Mode                   string   `json:"mode,omitempty"`
	ID                     string   `json:"id"`
	Label                  string   `json:"label"`
	Kind                   string   `json:"kind"`
	Provider               string   `json:"provider"`
	AccountID              int64    `json:"accountId"`
	AccountIDs             []int64  `json:"accountIds,omitempty"`
	UpstreamModel          string   `json:"upstreamModel"`
	ResourceID             string   `json:"resourceId"`
	Region                 string   `json:"region"`
	Groups                 []int64  `json:"groups"`
	Languages              []string `json:"languages"`
	Voices                 []string `json:"voices"`
	PointsPerMinute        *float64 `json:"pointsPerMinute,omitempty"`
	MinimumBillableSeconds *int64   `json:"minimumBillableSeconds,omitempty"`
	USDPerUnit             *float64 `json:"usdPerUnit"`
	Unit                   string   `json:"unit"`
	Version                string   `json:"version"`
	Enabled                bool     `json:"enabled"`
}

func (m Model) EffectiveMode() string {
	if m.Mode != "" {
		return m.Mode
	}
	if m.Kind == "asr" {
		return ModeRealtime
	}
	return ModeSingle
}

const MaxSupplierAccounts = 20

// SupplierAccountIDs 返回有序供应商账号，并兼容旧的单账号配置。
func (m Model) SupplierAccountIDs() []int64 {
	if len(m.AccountIDs) != 0 {
		return m.AccountIDs
	}
	return []int64{m.AccountID}
}

func (m Model) Validate() error {
	if len(m.AccountIDs) > MaxSupplierAccounts || (len(m.AccountIDs) > 0 && m.AccountIDs[0] != m.AccountID) {
		return fmt.Errorf("语音供应商账号列表无效")
	}
	seenAccounts := make(map[int64]bool, len(m.AccountIDs))
	for _, id := range m.AccountIDs {
		if id <= 0 || seenAccounts[id] {
			return fmt.Errorf("语音供应商账号列表包含无效或重复账号")
		}
		seenAccounts[id] = true
	}
	if mode := m.EffectiveMode(); mode != ModeRealtime && mode != ModeSingle {
		return fmt.Errorf("语音服务模式无效")
	}
	if m.ID == "" || len(m.ID) > 100 || m.Label == "" || len(m.Groups) == 0 || len(m.Groups) > 100 || m.AccountID <= 0 || m.Version == "" {
		return fmt.Errorf("语音服务价格或归属无效")
	}
	if m.Provider != "aliyun" && m.Provider != "volcengine" {
		return fmt.Errorf("语音供应商无效")
	}
	if m.Unit != m.MeterUnit() || (m.Kind != "asr" && m.Kind != "tts") {
		return fmt.Errorf("语音计价单位无效")
	}
	if m.DurationPricing() {
		if m.USDPerUnit != nil || !validSpeechPrice(m.PointsPerMinute) ||
			(m.MinimumBillableSeconds != nil && (*m.MinimumBillableSeconds < 0 || *m.MinimumBillableSeconds > 9007199254740991)) {
			return fmt.Errorf("语音分钟积分价或最低计费时长无效")
		}
		price := decimal.NewFromFloat(*m.PointsPerMinute)
		if !price.Equal(price.Round(8)) {
			return fmt.Errorf("语音分钟积分价最多支持 8 位小数")
		}
		// 两小时为现有实时识别会话的最大用量，也覆盖合成输出上限。
		if _, err := m.DurationPoints(0, 7200); err != nil {
			return fmt.Errorf("语音最低计费金额超出范围")
		}
	} else if m.MinimumBillableSeconds != nil || !validSpeechPrice(m.USDPerUnit) {
		return fmt.Errorf("语音服务单价无效")
	}
	if m.Provider == "volcengine" && m.ResourceID == "" {
		return fmt.Errorf("火山语音必须配置资源 ID")
	}
	if m.Engine != "" && (m.Provider != "aliyun" || m.Kind != "asr" || m.Engine != "dashscope" && m.Engine != "nls") {
		return fmt.Errorf("语音接入类型无效")
	}
	if m.Engine == "dashscope" && (m.Region != "cn-beijing" || m.UpstreamModel != "qwen-audio-3.1-asr-flash-streaming" && m.UpstreamModel != "fun-asr-realtime") {
		return fmt.Errorf("百炼识别模型或地域无效")
	}
	if m.Default && !m.Enabled {
		return fmt.Errorf("SPEECH_DEFAULT_INVALID")
	}
	if m.Provider == "aliyun" && m.Kind == "asr" && m.Engine != "dashscope" && m.Region != "cn-shanghai" {
		return fmt.Errorf("首版阿里 NLS 仅开放上海地域")
	}
	if m.Provider == "aliyun" && m.Kind == "tts" && (m.UpstreamModel == "" || m.Region != "cn-beijing") {
		return fmt.Errorf("CosyVoice 需配置北京地域和模型")
	}
	if len(m.Label) > 100 || len(m.Version) > 100 || len(m.UpstreamModel) > 100 || len(m.ResourceID) > 100 || len(m.Languages) > 100 || len(m.Voices) > 100 {
		return fmt.Errorf("语音配置范围无效")
	}
	for _, id := range m.Groups {
		if id <= 0 {
			return fmt.Errorf("语音授权分组无效")
		}
	}
	for _, v := range append(append([]string{}, m.Languages...), m.Voices...) {
		if len(v) == 0 || len(v) > 100 {
			return fmt.Errorf("语音语言或音色无效")
		}
	}
	if m.Kind == "asr" {
		if _, err := m.ASRLanguage(""); err != nil {
			return err
		}
	}
	if m.Kind == "tts" && len(m.Voices) == 0 {
		return fmt.Errorf("朗读必须配置允许音色")
	}
	return nil
}

// 阿里 NLS 语言由 AppKey 所属项目模型决定；一个目录项只声明一种经过验证的语言。
// 字节当前 bigmodel 接口使用自动识别，不能把语言选项伪装为强制切换。
func (m Model) ASRLanguage(language string) (string, error) {
	if len(m.Languages) != 1 {
		return "", fmt.Errorf("SPEECH_ASR_LANGUAGE_CONFIG_INVALID")
	}
	fixed := m.Languages[0]
	if m.Engine == "dashscope" {
		if fixed != "auto" || language != "" && language != "auto" {
			return "", fmt.Errorf("SPEECH_LANGUAGE_UNSUPPORTED")
		}
		return fixed, nil
	}
	if m.Provider == "volcengine" && fixed != "auto" {
		return "", fmt.Errorf("SPEECH_ASR_LANGUAGE_CONFIG_INVALID")
	}
	if m.Provider == "aliyun" && fixed != "zh-CN" && fixed != "en-US" {
		return "", fmt.Errorf("SPEECH_ASR_LANGUAGE_CONFIG_INVALID")
	}
	if language != "" && language != fixed {
		return "", fmt.Errorf("SPEECH_LANGUAGE_UNSUPPORTED")
	}
	return fixed, nil
}

// AcceptsLanguage 仅开放目录声明的语言；适配器另校验固定模型约束。
func (m Model) AcceptsLanguage(language string) bool {
	if len(language) > 32 {
		return false
	}
	if language == "" {
		return true
	}
	for _, v := range m.Languages {
		if v == language {
			return true
		}
	}
	return false
}
func (m Model) Allows(group int64) bool {
	if !m.Enabled || m.Validate() != nil {
		return false
	}
	for _, id := range m.Groups {
		if id == group {
			return true
		}
	}
	return false
}

const DefaultMinimumBillableSeconds = 6

func validSpeechPrice(value *float64) bool {
	return value != nil && *value >= 0 && !math.IsNaN(*value) && !math.IsInf(*value, 0)
}

func (m Model) DurationPricing() bool { return m.PointsPerMinute != nil }

func (m Model) MinimumSeconds() int64 {
	if m.MinimumBillableSeconds == nil {
		return DefaultMinimumBillableSeconds
	}
	return *m.MinimumBillableSeconds
}

func (m Model) MeterUnit() string {
	if m.DurationPricing() || m.Kind == "asr" {
		return "seconds"
	}
	return "characters"
}

func (m Model) BillableSeconds(seconds float64) float64 {
	if seconds <= 0 {
		return 0
	}
	return max(seconds, float64(m.MinimumSeconds()))
}

// DurationPoints 返回累计应扣额的差额，同一会话只应用一次最低时长。
func (m Model) DurationPoints(prior, seconds float64) (float64, error) {
	if !validSpeechPrice(m.PointsPerMinute) || prior < 0 || seconds < 0 ||
		math.IsNaN(prior+seconds) || math.IsInf(prior+seconds, 0) {
		return 0, ErrUnavailable
	}
	price := decimal.NewFromFloat(*m.PointsPerMinute)
	minimum := decimal.NewFromInt(m.MinimumSeconds())
	total := func(duration decimal.Decimal) decimal.Decimal {
		if !duration.IsPositive() {
			return decimal.Zero
		}
		return decimal.Max(duration, minimum).Mul(price).DivRound(decimal.NewFromInt(60), 8)
	}
	previous := decimal.NewFromFloat(prior).Round(8)
	amount := total(previous.Add(decimal.NewFromFloat(seconds).Round(8))).Sub(total(previous))
	if amount.GreaterThanOrEqual(decimal.New(1, 12)) {
		return 0, ErrUnavailable
	}
	value, _ := amount.Float64()
	return value, nil
}

func (m Model) Cost(quantity float64) (float64, error) {
	if m.DurationPricing() || m.Validate() != nil || quantity < 0 || math.IsNaN(quantity) || math.IsInf(quantity, 0) {
		return 0, ErrUnavailable
	}
	value, _ := decimal.NewFromFloat(quantity).Mul(decimal.NewFromFloat(*m.USDPerUnit)).Round(8).Float64()
	return value, nil
}

type Credentials struct {
	APIKey, AppKey, AccessKeyID, AccessKeySecret, WorkspaceID string
	MaxConcurrency                                            int
}
type Segment struct {
	ID      string `json:"id"`
	StartMS int64  `json:"startMs"`
	EndMS   int64  `json:"endMs"`
	Text    string `json:"text"`
	Final   bool   `json:"final"`
}
type ASR interface {
	Send(context.Context, []byte) error
	Finish(context.Context) error
	Close() error
}
type Adapter interface {
	StartASR(context.Context, Model, Credentials, string, func(Segment) error) (ASR, error)
	Synthesize(context.Context, Model, Credentials, string, string, func([]byte) error) (int64, error)
}

/** 字符规则是价格版本的一部分；不将供应商计费字符等同 UTF-8 字节数。 */
func AliyunCharacters(text string) (int64, error) {
	if !utf8.ValidString(text) || len(text) > 64000 {
		return 0, fmt.Errorf("TTS_TEXT_INVALID")
	}
	var n int64
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			n += 2
		} else {
			n++
		}
	}
	return n, nil
}
func PCMSeconds(pcm []byte) (float64, error) {
	if len(pcm) == 0 || len(pcm)%2 != 0 || len(pcm) > 16000 {
		return 0, fmt.Errorf("PCM_INVALID")
	}
	return float64(len(pcm)) / 32000, nil
}
