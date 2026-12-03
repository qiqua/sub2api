export default {
  title: 'OAuth 导入默认设置', intro: '为新导入的 OAuth 账号设置默认值。重复导入会保留已有账号的设置。',
  denied: '此操作需要完整管理员权限。', platform: '平台', enabled: '对新导入的 OAuth 账号应用默认设置',
  loading: '正在加载导入设置和分组…', loadError: '无法加载导入设置。', retry: '重试', save: '保存默认设置', saving: '正在保存…', saved: '已保存导入设置。', saveError: '无法保存导入设置。', discard: '放弃更改', dirty: '请先保存或放弃更改，再切换平台。',
  schedule: '按来源自动调度', jsonSchedule: '自动调度符合条件的 JSON 导入账号', twoFaSchedule: '自动调度通过双因素认证导入的账号', scheduleHint: '启用默认设置后，未勾选的来源在导入后暂停调度。没有可用凭据的账号始终以暂停状态导入。',
  groups: '初始分组', noGroups: '此平台没有可用的活跃分组。', stale: '不可用分组 #{id}', staleHint: '请先移除不可用的分组，再保存设置。',
  overrides: '账号默认值', inherit: '留空表示保留账号原本的值。', concurrency: '并发数', priority: '优先级', load_factor: '负载系数', rate_multiplier: '计费倍率',
  models: '模型 ID', modelsHint: '每行填写一个完整模型 ID。留空表示保留账号原本的模型范围。',
  bps: 'Excel / BPS', bpsEnabled: '为符合条件的新导入账号启用 BPS', bpsHint: '仅适用于符合条件的 OpenAI OAuth 主账号，免费账号、PAT 和代理身份均不适用。使用 BPS 还需单独完成 Excel 授权。',
  allModels: '允许所有 BPS 模型', bpsModels: 'BPS 模型 ID（每行一个）', bpsScope: '请至少选择一个 BPS 模型，或允许所有 BPS 模型。', image: '允许 BPS 图像工具', search: '允许 BPS 搜索工具',
  method: '导入方式', json: 'JSON 文件', oauth: 'OpenAI 双因素登录', oauthHint: '请在新标签页中登录 OpenAI。此导入方式需要 OpenAI 确认已完成多因素认证。如无法确认，请改用常规 OAuth 创建账号。',
  name: '账号名称', proxy: '代理 ID（选填）', generate: '生成登录链接', generating: '正在生成链接…', open: '前往 OpenAI 登录（新标签页）', callback: '完整回调地址', callbackHint: '登录后，从新标签页地址栏复制完整的回调地址。即使本地页面未能打开，也可以复制地址。', invalidLink: '无法启动会话，请重新生成登录链接。', invalidCallback: '请粘贴本次登录的完整回调地址，包括 code 和 state 参数。', restart: '重新开始授权', finish: '导入已授权账号', completing: '正在导入账号…', failed: '未能完成 OAuth 导入。',
  created: '已创建账号 #{id}。', reused: '已复用账号 #{id}。', ready: '已启用调度。', paused: '已暂停调度。', close: '关闭',
  jsonCounts: '复用账号 {reused} 个，暂停调度 {paused} 个。', pauseReasons: { missing_credentials: '缺少凭据', expired_credentials: '凭据已过期', account_expired: '账号已过期', auto_schedule_disabled: '该导入来源未启用自动调度' }
}
