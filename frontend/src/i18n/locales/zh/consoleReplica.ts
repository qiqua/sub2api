export default {
  usageStats: {
    title: '使用量统计',
    description: '查看 Token 使用量和成本统计',
  },
  leaderboard: {
    title: '排行榜',
    description: '用户消费榜按计费来源分别排名；模型和密钥只统计我的账户。',
    period: '统计周期', today: '今天', week: '近 7 天', month: '近 30 天',
    dimension: '排行维度',
    tabs: { balance_users: '余额用户', subscription_users: '订阅用户', models: '我的模型', api_keys: '我的 API 密钥' },
    loading: '正在读取排行榜…', loadError: '未能读取排行榜，请刷新重试。',
    empty: '所选周期没有用量记录。',
    coverage: '{start} 至 {end}，显示 {count} / {total} 项',
    rank: '排名', user: '用户', model: '模型', key: '密钥', self: '我', anonymous: '匿名用户',
    spend: '实际消费', requests: '请求数', tokens: 'Tokens',
    totalSpend: '总消费', totalRequests: '总请求数', totalTokens: '总 Token', myRank: '我的排名', unranked: '未上榜',
  },
  routeSettings: {
    title: '路由设置',
    description: '管理 API 密钥的主分组与同平台候选分组',
  },
  rechargeCenter: {
    title: '充值中心',
    description: '购买余额充值包、订阅套餐并查看订单',
  },
}
