import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { bulkUpdate, create, list, update } from '../keys'

const { get, post, put } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, post, put } }))

describe('API key bulk updates', () => {
  beforeEach(() => {
    put.mockReset()
  })

  it('updates each selected key once and preserves partial failures', async () => {
    const failure = { response: { status: 403, data: { detail: 'Forbidden' } } }
    put.mockImplementation((url: string) => url === '/keys/2'
      ? Promise.reject(failure)
      : Promise.resolve({ data: { id: Number(url.split('/').pop()) } }))

    const updates = { group_id: 12, quota: 0, expires_at: '', ip_whitelist: [] }
    const result = await bulkUpdate([1, 2, 1, 3], updates)

    expect(put.mock.calls).toEqual([
      ['/keys/1', updates], ['/keys/2', updates], ['/keys/3', updates]
    ])
    expect(result).toEqual({ succeededIds: [1, 3], failures: [{ id: 2, error: failure }] })
  })

  it('limits in-flight requests and continues after a failed batch member', async () => {
    const settle: Array<() => void> = []
    let inFlight = 0
    let peak = 0
    put.mockImplementation(() => new Promise((resolve, reject) => {
      inFlight++
      peak = Math.max(peak, inFlight)
      const index = settle.length
      settle.push(() => {
        inFlight--
        if (index === 0) reject(new Error('network error'))
        else resolve({ data: {} })
      })
    }))

    const pending = bulkUpdate([1, 2, 3, 4, 5, 6, 7], { status: 'inactive' })
    expect(put).toHaveBeenCalledTimes(5)
    settle.slice(0, 4).forEach((finish) => finish())
    await flushPromises()
    expect(put).toHaveBeenCalledTimes(5)
    settle[4]()
    await flushPromises()
    expect(put).toHaveBeenCalledTimes(7)
    settle.slice(5).forEach((finish) => finish())
    const result = await pending

    expect(peak).toBe(5)
    expect(result.succeededIds).toEqual([2, 3, 4, 5, 6, 7])
    expect(result.failures.map(({ id }) => id)).toEqual([1])
  })

  it('does not send requests when no keys are selected', async () => {
    expect(await bulkUpdate([], { quota: 0 })).toEqual({ succeededIds: [], failures: [] })
    expect(put).not.toHaveBeenCalled()
  })
})

describe('API key concurrency contract', () => {
  beforeEach(() => {
    post.mockReset().mockResolvedValue({ data: {} })
    put.mockReset().mockResolvedValue({ data: {} })
    get.mockReset()
  })

  it.each([{}, { concurrency_limit: 0 }, { concurrency_limit: 7 }, { concurrency_limit: 2147483647 }])(
    'preserves the exact concurrency fields %j across mutations', async (limits) => {
      await create('primary', undefined, undefined, undefined, undefined, undefined, undefined, limits)
      await update(1, { ...limits, name: 'renamed' })
      await bulkUpdate([2, 3], { ...limits, status: 'active' })
      expect(post.mock.calls[0]).toStrictEqual(['/keys', { name: 'primary', ...limits }])
      expect(put.mock.calls).toStrictEqual([
        ['/keys/1', { name: 'renamed', ...limits }],
        ['/keys/2', { status: 'active', ...limits }],
        ['/keys/3', { status: 'active', ...limits }],
      ])
    }
  )

  it.each([-1, 0.5, 2147483648, Infinity, NaN, null, '0', false])(
    'rejects invalid runtime limit %j before making any request', async (value) => {
      const limits = { concurrency_limit: value as number }
      await expect(create('primary', undefined, undefined, undefined, undefined, undefined, undefined, limits))
        .rejects.toThrow('concurrency_limit')
      await expect(update(1, limits)).rejects.toThrow('concurrency_limit')
      await expect(bulkUpdate([1, 2], limits)).rejects.toThrow('concurrency_limit')
      expect(post).not.toHaveBeenCalled()
      expect(put).not.toHaveBeenCalled()
    }
  )

  it('retains absent and measured queue counts in list responses', async () => {
    const items = [{ id: 1, concurrency_limit: 2 }, { id: 2, concurrency_limit: 3, waiting_count: 0 }]
    get.mockResolvedValue({ data: { items } })
    expect((await list()).items).toStrictEqual(items)
  })
})
