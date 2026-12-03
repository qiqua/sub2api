export default {
  usageStats: {
    title: 'Usage Statistics',
    description: 'Review token usage and cost statistics',
  },
  leaderboard: {
    title: 'Leaderboard',
    description: 'Users are ranked by billing source. Model and key rankings cover only your account.',
    period: 'Period', today: 'Today', week: 'Last 7 days', month: 'Last 30 days',
    dimension: 'Rank by',
    tabs: { balance_users: 'Balance users', subscription_users: 'Subscription users', models: 'My models', api_keys: 'My API keys' },
    loading: 'Loading rankings…', loadError: 'Could not load rankings. Refresh to try again.',
    empty: 'No usage recorded for this period.',
    coverage: '{start} to {end}, showing {count} of {total}',
    rank: 'Rank', user: 'User', model: 'Model', key: 'Key', self: 'Me', anonymous: 'Anonymous user',
    spend: 'Actual spend', requests: 'Requests', tokens: 'Tokens',
    totalSpend: 'Total spend', totalRequests: 'Total requests', totalTokens: 'Total tokens', myRank: 'My rank', unranked: 'Not ranked',
  },
  routeSettings: {
    title: 'Route Settings',
    description: 'Manage primary and alternative groups for your API keys',
  },
  rechargeCenter: {
    title: 'Recharge Center',
    description: 'Purchase balance packages, subscriptions, and review orders',
  },
}
