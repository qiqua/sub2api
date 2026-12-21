package service

/**
 * [INPUT]: 依赖 service 层平台常量（PlatformTypeSafe、PlatformOllamaCloud）
 * [OUTPUT]: 对外提供 PlatformSupportsSystemOne 与 SystemOneCapablePlatforms 能力判定函数
 * [POS]: 位于 service 层平台能力注册表，作为路由守卫、管理端模型校验与转发层的单一事实来源
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */

// PlatformSupportsSystemOne 报告平台的 API Key 账号是否说原生 System One 协议。
// Ollama Cloud 仍然同时提供其常规协议，System One 只是新增入口。
func PlatformSupportsSystemOne(platform string) bool {
	switch platform {
	case PlatformTypeSafe, PlatformOllamaCloud:
		return true
	default:
		return false
	}
}

// SystemOneCapablePlatforms 返回可说原生 System One 协议的平台清单（按登记顺序）。
func SystemOneCapablePlatforms() []string {
	return []string{PlatformTypeSafe, PlatformOllamaCloud}
}
