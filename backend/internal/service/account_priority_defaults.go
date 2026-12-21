/**
 * [INPUT]: 依赖 strings 标准库与 PlatformOpenAI / AccountTypeOAuth 常量
 * [OUTPUT]: 对外提供 normalizeOpenAIAccountPriority 默认套餐优先级归一函数
 * [POS]: internal/service 的账号初始优先级策略器，在创建/导入 OpenAI OAuth 账号时分层设定默认优先级
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package service

import "strings"

// ============================================================================
// OpenAI OAuth Plan-Based Default Priorities
// ============================================================================

const (
	openAIPlusDefaultAccountPriority = 20
	openAIProDefaultAccountPriority  = 100
	openAIFreeDefaultAccountPriority = 200
)

// normalizeOpenAIAccountPriority 根据 OpenAI OAuth 凭据中的套餐类型设定合理的初始调度优先级（数值越小越优先）：
//   - Team / Business 保持高优（如默认 1）
//   - Plus 默认落位 20（仅当调用方传入表单/导入默认值 0/1/8/50 时覆盖，保留手工自定义值）
//   - Pro / ProLite / ProMax 默认落位 100（保护高单价订阅不被先耗尽，保留手工自定义值）
//   - Free 固定落位 200（仅对默认优先级覆盖，保留显式指定的非默认优先级）
func normalizeOpenAIAccountPriority(platform, accountType string, credentials map[string]any, priority int) int {
	if platform != PlatformOpenAI || accountType != AccountTypeOAuth || len(credentials) == 0 {
		return priority
	}
	planType, _ := credentials["plan_type"].(string)
	if strings.TrimSpace(planType) == "" {
		planType, _ = credentials["chatgpt_plan_type"].(string)
	}
	trimmed := strings.TrimSpace(planType)
	if trimmed == "" {
		return priority
	}
	if strings.EqualFold(trimmed, "free") {
		if priority == 0 || priority == 1 || priority == 50 {
			return openAIFreeDefaultAccountPriority
		}
		return priority
	}
	plan := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(trimmed))
	if plan == "pro" || plan == "prolite" || plan == "promax" || plan == "chatgptpro" {
		if priority == 0 || priority == 1 || priority == 50 {
			return openAIProDefaultAccountPriority
		}
		return priority
	}
	if strings.EqualFold(trimmed, "plus") {
		if priority == 0 || priority == 1 || priority == 8 || priority == 50 {
			return openAIPlusDefaultAccountPriority
		}
	}
	return priority
}
