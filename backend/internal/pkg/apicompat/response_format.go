/**
 * [INPUT]: 依赖 encoding/json 与内部原始 JSON 字节裁剪工具
 * [OUTPUT]: 对外提供 Chat、Responses 与 Anthropic 结构化输出格式（json_schema）互转函数
 * [POS]: internal/pkg/apicompat 的结构化输出格式转换层，确保仅严格 schema 进入 Claude output_config.format
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
package apicompat

import "encoding/json"

func chatResponseFormatToResponsesTextFormat(raw json.RawMessage) json.RawMessage {
	raw = normalizedRawJSON(raw)
	if len(raw) == 0 {
		return nil
	}

	obj, ok := rawJSONObject(raw)
	if !ok || rawString(obj["type"]) != "json_schema" {
		return raw
	}

	schemaRaw := normalizedRawJSON(obj["json_schema"])
	if len(schemaRaw) == 0 {
		return raw
	}

	var schema map[string]json.RawMessage
	if err := json.Unmarshal(schemaRaw, &schema); err != nil {
		return raw
	}
	schema["type"] = rawJSONString("json_schema")
	// Chat Completions defaults strict to false while Responses defaults to strict,
	// so make the intended mode explicit to avoid the upstream rejecting the schema.
	if _, ok := schema["strict"]; !ok {
		schema["strict"] = json.RawMessage("false")
	}

	out, err := json.Marshal(schema)
	if err != nil {
		return raw
	}
	return out
}

func responsesTextFormatToChatResponseFormat(raw json.RawMessage) json.RawMessage {
	raw = normalizedRawJSON(raw)
	if len(raw) == 0 {
		return nil
	}

	obj, ok := rawJSONObject(raw)
	if !ok || rawString(obj["type"]) != "json_schema" {
		return raw
	}
	if _, alreadyChatShape := obj["json_schema"]; alreadyChatShape {
		return raw
	}

	schema := make(map[string]json.RawMessage, len(obj))
	for key, value := range obj {
		if key == "type" {
			continue
		}
		schema[key] = value
	}
	if len(schema) == 0 {
		return raw
	}

	schemaRaw, err := json.Marshal(schema)
	if err != nil {
		return raw
	}
	out, err := json.Marshal(map[string]json.RawMessage{
		"type":        rawJSONString("json_schema"),
		"json_schema": schemaRaw,
	})
	if err != nil {
		return raw
	}
	return out
}

// responsesTextFormatToAnthropicOutputFormat 将严格模式的 Responses json_schema 转换为 Anthropic output_config.format。
func responsesTextFormatToAnthropicOutputFormat(raw json.RawMessage) json.RawMessage {
	raw = normalizedRawJSON(raw)
	if len(raw) == 0 {
		return nil
	}
	obj, ok := rawJSONObject(raw)
	if !ok || rawString(obj["type"]) != "json_schema" {
		return nil
	}
	if strict, present := obj["strict"]; present && string(bytesTrimSpace(strict)) != "true" {
		return nil
	}
	schema := normalizedRawJSON(obj["schema"])
	if _, isObject := rawJSONObject(schema); !isObject {
		return nil
	}
	out, err := json.Marshal(map[string]json.RawMessage{
		"type":   rawJSONString("json_schema"),
		"schema": schema,
	})
	if err != nil {
		return nil
	}
	return out
}

func normalizedRawJSON(raw json.RawMessage) json.RawMessage {
	raw = bytesTrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}

func rawJSONObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, false
	}
	return obj, true
}

func rawJSONString(value string) json.RawMessage {
	data, _ := json.Marshal(value)
	return data
}
