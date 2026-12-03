import { beforeEach, describe, expect, it, vi } from 'vitest'
import { scheduledTestsAPI as api } from '@/api/admin/scheduledTests'

const { get, post, put } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, post, put } }))

const plan = '/admin/scheduled-test-plans/17'

describe('scheduled quality test API', () => {
  beforeEach(() => { vi.resetAllMocks() })

  it('keeps quality evidence and ownership history scoped to their plan', async () => {
    get.mockResolvedValue({ data: null })
    await expect(api.listQualityRuns(17, 12)).resolves.toEqual([])
    await expect(api.listQualityActions(17, 4)).resolves.toEqual([])
    await expect(api.listQualityHolds(17)).resolves.toEqual([])
    expect(get.mock.calls).toEqual([
      [`${plan}/quality-runs`, { params: { limit: 12 } }],
      [`${plan}/quality-actions`, { params: { limit: 4 } }],
      [`${plan}/quality-holds`],
    ])
  })

  it('runs the selected plan and leaves release attribution to the server', async () => {
    post.mockResolvedValueOnce({ data: { id: 81, verdict: 'pass' } }).mockResolvedValueOnce({})
    await expect(api.runQualityNow(17)).resolves.toEqual({ id: 81, verdict: 'pass' })
    await api.releaseQuality(17)
    expect(post.mock.calls).toEqual([
      [`${plan}/quality-run`, undefined, { timeout: 120_000 }],
      [`${plan}/quality-release`],
    ])
  })

  it('preserves omitted quality on a toggle and sends explicit null on a conversion', async () => {
    put.mockResolvedValue({ data: {} })
    await api.update(17, { enabled: false })
    await api.update(17, { quality: null, quality_epoch: 3 })
    expect(put.mock.calls).toEqual([[plan, { enabled: false }], [plan, { quality: null, quality_epoch: 3 }]])
  })
})
