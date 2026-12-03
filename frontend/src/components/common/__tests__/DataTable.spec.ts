import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import type { Column } from '../types'

import DataTable from '../DataTable.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, args?: { column?: string }) => args?.column ? `${key} ${args.column}` : key
  })
}))

const stubDesktopMatchMedia = () => {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches: true,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn()
    }))
  })
}

const stubMobileMatchMedia = () => {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn()
    }))
  })
}

describe('DataTable', () => {
  beforeEach(() => {
    stubDesktopMatchMedia()
    localStorage.clear()
  })

  it('renders paired sort arrows and highlights the active direction', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [
          { key: 'name', label: 'Name', sortable: true },
          { key: 'created_at', label: 'Created', sortable: true }
        ],
        data: [
          { id: 1, name: 'Beta', created_at: '2026-01-02T00:00:00Z' },
          { id: 2, name: 'Alpha', created_at: '2026-01-01T00:00:00Z' }
        ],
        defaultSortKey: 'name',
        defaultSortOrder: 'asc'
      },
      slots: {
        'header-name': '<span data-test="custom-name-header">Name</span>'
      }
    })

    await wrapper.vm.$nextTick()

    const nameHeader = wrapper.findAll('th')[0]
    expect(nameHeader.find('[data-test="custom-name-header"]').exists()).toBe(true)
    expect(nameHeader.attributes('aria-sort')).toBe('ascending')
    expect(nameHeader.findAll('svg')).toHaveLength(2)
    expect(nameHeader.findAll('svg')[0].classes()).toContain('text-primary-600')
    expect(nameHeader.findAll('svg')[1].classes()).toContain('text-gray-300')

    await nameHeader.trigger('click')
    await wrapper.vm.$nextTick()

    expect(nameHeader.attributes('aria-sort')).toBe('descending')
    expect(nameHeader.findAll('svg')[0].classes()).toContain('text-gray-300')
    expect(nameHeader.findAll('svg')[1].classes()).toContain('text-primary-600')
  })

  it('renders every row with no virtual padding spacer for small datasets (virtualization off)', async () => {
    const data = Array.from({ length: 8 }, (_, i) => ({ id: i + 1, name: `Row ${i + 1}` }))
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data
      }
    })

    await wrapper.vm.$nextTick()

    // Virtualization is OFF for a small list…
    expect((wrapper.vm as any).shouldVirtualize).toBe(false)
    // …every row is in the DOM…
    expect(wrapper.findAll('tbody tr[data-index]')).toHaveLength(data.length)
    // …and there are no aria-hidden virtual padding spacer rows.
    expect(wrapper.findAll('tbody tr[aria-hidden="true"]')).toHaveLength(0)
  })

  it('switches to windowed rendering once row count exceeds virtualizeThreshold', async () => {
    const data = Array.from({ length: 12 }, (_, i) => ({ id: i + 1, name: `Row ${i + 1}` }))
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data,
        virtualizeThreshold: 3
      }
    })

    await wrapper.vm.$nextTick()

    // Virtualization is ON: the mode-switch decision flipped…
    expect((wrapper.vm as any).shouldVirtualize).toBe(true)
    // …and the virtualizer drives off the full row count.
    const exposed = (wrapper.vm as any).virtualizer
    const instance = exposed?.value ?? exposed
    expect(instance.options.count).toBe(data.length)
  })

  it('keys the virtualizer size cache by row identity, not index (avoids stale heights on sort/filter)', async () => {
    const data = Array.from({ length: 12 }, (_, i) => ({ id: 100 + i, name: `Row ${i + 1}` }))
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data,
        rowKey: 'id',
        virtualizeThreshold: 3
      }
    })

    await wrapper.vm.$nextTick()

    const exposed = (wrapper.vm as any).virtualizer
    const instance = exposed?.value ?? exposed
    // getItemKey must resolve to the row's stable key (id), not the positional index.
    expect(instance.options.getItemKey(0)).toBe(100)
    expect(instance.options.getItemKey(5)).toBe(105)
  })

  it('clears stale row and element caches when pagination replaces the row ID set', async () => {
    const firstPage = Array.from({ length: 100 }, (_, i) => ({ id: i + 1, name: `First ${i + 1}` }))
    const secondPage = Array.from({ length: 100 }, (_, i) => ({ id: i + 101, name: `Second ${i + 1}` }))
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data: firstPage,
        rowKey: 'id',
        virtualizeThreshold: 1
      }
    })

    await wrapper.vm.$nextTick()

    const exposed = (wrapper.vm as any).virtualizer
    const instance = exposed?.value ?? exposed
    const firstPageIDs = firstPage.map(row => row.id)
    ;(instance as any).itemSizeCache = new Map(firstPageIDs.map(id => [id, 156]))
    instance.elementsCache.clear()
    for (const id of firstPageIDs) {
      instance.elementsCache.set(id, document.createElement('tr'))
    }
    const measureElementSpy = vi.spyOn(instance, 'measureElement')

    await wrapper.setProps({ data: secondPage })
    await wrapper.vm.$nextTick()

    const sizeCache = (instance as any).itemSizeCache as Map<number, number>
    expect(sizeCache.size).toBeLessThanOrEqual(secondPage.length)
    expect(instance.elementsCache.size).toBeLessThanOrEqual(secondPage.length)
    expect(firstPageIDs.some(id => sizeCache.has(id))).toBe(false)
    expect(firstPageIDs.some(id => instance.elementsCache.has(id))).toBe(false)
    expect(measureElementSpy.mock.calls.some(([node]) => node === null)).toBe(true)
  })

  it('clears stale caches when equal-length pages replace rows without stable keys', async () => {
    const firstPage = Array.from({ length: 12 }, (_, i) => ({ name: `First ${i + 1}` }))
    const secondPage = Array.from({ length: 12 }, (_, i) => ({ name: `Second ${i + 1}` }))
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data: firstPage,
        virtualizeThreshold: 1
      }
    })

    await wrapper.vm.$nextTick()

    const exposed = (wrapper.vm as any).virtualizer
    const instance = exposed?.value ?? exposed
    const measureElementSpy = vi.spyOn(instance, 'measureElement')

    await wrapper.setProps({ data: secondPage })
    await wrapper.vm.$nextTick()

    expect(measureElementSpy.mock.calls.some(([node]) => node === null)).toBe(true)
  })

  it('conservatively clears caches when duplicate row-key multiplicity changes', async () => {
    const firstPage = [
      { id: 1, name: 'First A' },
      { id: 1, name: 'First B' },
      { id: 2, name: 'First C' }
    ]
    const secondPage = [
      { id: 1, name: 'Second A' },
      { id: 2, name: 'Second B' },
      { id: 2, name: 'Second C' }
    ]
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data: firstPage,
        rowKey: 'id',
        virtualizeThreshold: 1
      }
    })

    await wrapper.vm.$nextTick()

    const exposed = (wrapper.vm as any).virtualizer
    const instance = exposed?.value ?? exposed
    const measureElementSpy = vi.spyOn(instance, 'measureElement')

    await wrapper.setProps({ data: secondPage })
    await wrapper.vm.$nextTick()

    expect(measureElementSpy.mock.calls.some(([node]) => node === null)).toBe(true)
  })

  it('preserves cache when rows without stable keys only reorder the same objects', async () => {
    const data = Array.from({ length: 12 }, (_, i) => ({ name: `Row ${i + 1}` }))
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data,
        virtualizeThreshold: 1
      }
    })

    await wrapper.vm.$nextTick()

    const exposed = (wrapper.vm as any).virtualizer
    const instance = exposed?.value ?? exposed
    const measureSpy = vi.spyOn(instance, 'measure')

    await wrapper.setProps({ data: [...data].reverse() })
    await wrapper.vm.$nextTick()

    expect(measureSpy).not.toHaveBeenCalled()
  })

  it('preserves stable row height cache when the same row IDs are only reordered', async () => {
    const data = Array.from({ length: 100 }, (_, i) => ({ id: i + 1, name: `Row ${i + 1}` }))
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data,
        rowKey: 'id',
        virtualizeThreshold: 1
      }
    })

    await wrapper.vm.$nextTick()

    const exposed = (wrapper.vm as any).virtualizer
    const instance = exposed?.value ?? exposed
    ;(instance as any).itemSizeCache = new Map(data.map(row => [row.id, 156]))
    const measureSpy = vi.spyOn(instance, 'measure')

    await wrapper.setProps({ data: [...data].reverse() })
    await wrapper.vm.$nextTick()

    const sizeCache = (instance as any).itemSizeCache as Map<number, number>
    expect(measureSpy).not.toHaveBeenCalled()
    expect(sizeCache.size).toBe(100)
  })

  it('emits controlled current-page selection while preserving off-page keys', async () => {
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data: [
          { id: 1, name: 'One' },
          { id: 2, name: 'Two' }
        ],
        rowKey: 'id',
        selectable: true,
        selectedKeys: [99]
      }
    })

    await wrapper.get('[data-test="select-all"]').setValue(true)

    const selectedAll = wrapper.emitted('update:selectedKeys')?.at(-1)?.[0]
    expect(selectedAll).toEqual([99, 1, 2])

    await wrapper.setProps({ selectedKeys: selectedAll as number[] })
    const rowCheckboxes = wrapper.findAll<HTMLInputElement>('[data-test="select-row"]')
    expect(rowCheckboxes.every((checkbox) => checkbox.element.checked)).toBe(true)

    await rowCheckboxes[0].setValue(false)

    expect(wrapper.emitted('update:selectedKeys')?.at(-1)?.[0]).toEqual([99, 2])
    expect(wrapper.emitted('selectionChange')?.at(-1)?.[0]).toEqual([99, 2])
  })

  it('keeps the single usage field shrinkable in a 320px mobile card', () => {
    stubMobileMatchMedia()
    const viewport = document.createElement('div')
    viewport.style.width = '320px'
    document.body.appendChild(viewport)
    const wrapper = mount(DataTable, {
      attachTo: viewport,
      props: {
        columns: [{ key: 'usage', label: 'Usage' }],
        data: [{ id: 1, usage: 'snapshot' }],
        rowKey: 'id'
      },
      slots: {
        'cell-usage': '<div data-test="usage-cell">snapshot</div>'
      }
    })

    expect(viewport.style.width).toBe('320px')
    expect(wrapper.findAll('[data-field="usage"]')).toHaveLength(1)
    expect(wrapper.find('[data-field="ollama_cloud_usage"]').exists()).toBe(false)
    const field = wrapper.get('[data-field="usage"]')
    expect(field.classes()).toContain('min-w-0')
    expect(field.get('span').classes()).toContain('max-w-[50%]')
    expect(field.get('div').classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full', '[overflow-wrap:anywhere]']))
    expect(wrapper.findAll('[data-test="usage-cell"]')).toHaveLength(1)

    wrapper.unmount()
    viewport.remove()
  })

  it('offers current-page select all in the mobile card layout', async () => {
    stubMobileMatchMedia()
    const wrapper = mount(DataTable, {
      props: {
        columns: [{ key: 'name', label: 'Name' }],
        data: [
          { id: 1, name: 'One' },
          { id: 2, name: 'Two' }
        ],
        rowKey: 'id',
        selectable: true,
        selectedKeys: [99]
      }
    })

    await wrapper.get('[data-test="select-all-mobile"]').setValue(true)

    expect(wrapper.emitted('update:selectedKeys')?.at(-1)?.[0]).toEqual([99, 1, 2])
  })
})

describe('desktop column resizing', () => {
  const name: Column = { key: 'name', label: 'Name', sortable: true, width: 180, minWidth: 100, maxWidth: 300 }
  const id: Column = { key: 'id', label: 'ID', width: 80 }
  const mountTable = (key = 'accounts:1') => mount(DataTable, {
    attachTo: document.body,
    props: {
      resizableColumns: true, columnWidthStorageKey: key, columns: [name, id],
      data: [{ id: 1, name: 'Account' }], selectedKeys: [1], selectable: true, serverSideSort: true
    }
  })
  const separator = '[role="separator"][aria-label$="Name"]'
  async function pointer(target: EventTarget, type: string, x: number, pointerId = 4) {
    const event = new MouseEvent(type, { clientX: x, bubbles: true, cancelable: true })
    Object.defineProperty(event, 'pointerId', { value: pointerId })
    target.dispatchEvent(event)
    await nextTick()
  }

  beforeEach(() => {
    stubDesktopMatchMedia()
    localStorage.clear()
  })

  it('persists a completed drag without sorting or changing selection', async () => {
    const wrapper = mountTable()
    const handle = wrapper.get<HTMLElement>(separator)
    const node = handle.element
    const capture = vi.fn(), release = vi.fn()
    Object.assign(node, { setPointerCapture: capture, hasPointerCapture: () => true, releasePointerCapture: release })
    await pointer(node, 'pointerdown', 100)
    await pointer(window, 'pointermove', 170)
    expect(handle.attributes('aria-valuenow')).toBe('250')
    expect(wrapper.findAll('col')[1].element.style.width).toBe('250px')
    expect(localStorage.getItem('accounts:1')).toBeNull()
    await pointer(window, 'pointerup', 170, 7)
    expect(wrapper.classes()).toContain('resizing-columns')
    await pointer(window, 'pointerup', 170)
    expect(capture).toHaveBeenCalledWith(4)
    expect(release).toHaveBeenCalledWith(4)
    await handle.trigger('click')
    expect(wrapper.emitted('sort')).toBeUndefined()
    expect(wrapper.emitted('selectionChange')).toBeUndefined()
    expect(wrapper.get<HTMLInputElement>('[data-test="select-row"]').element.checked).toBe(true)
    wrapper.unmount()
    const restored = mountTable()
    expect(restored.get(separator).attributes('aria-valuenow')).toBe('250')
    await restored.get(separator).trigger('dblclick')
    expect(restored.get(separator).attributes('aria-valuenow')).toBe('180')
    restored.unmount()
  })

  it('ignores the header click Chromium retargets after a cancelled resize', async () => {
    const wrapper = mountTable()
    const handle = wrapper.get(separator)
    const header = wrapper.get('th[aria-sort]')
    await pointer(handle.element, 'pointerdown', 100)
    await pointer(window, 'pointermove', 76)
    await handle.trigger('keydown', { key: 'Escape' })
    await pointer(header.element, 'pointerup', 76)
    header.element.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }))
    expect(wrapper.emitted('sort')).toBeUndefined()
    expect(handle.attributes('aria-valuenow')).toBe('180')

    await pointer(header.element, 'pointerdown', 76)
    await pointer(header.element, 'pointerup', 76)
    header.element.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 }))
    expect(wrapper.emitted('sort')).toHaveLength(1)
    wrapper.unmount()
  })

  it('uses bounded keyboard steps and restores widths by column, user and page', async () => {
    const wrapper = mountTable()
    const handle = wrapper.get(separator)
    expect(handle.attributes('tabindex')).toBe('0')
    expect(handle.attributes('aria-orientation')).toBe('vertical')
    for (const [key, shiftKey, width] of [
      ['ArrowLeft', false, '172'], ['ArrowRight', true, '196'], ['Home', false, '100'],
      ['ArrowLeft', true, '100'], ['End', false, '300'], ['ArrowRight', false, '300']
    ] as const) {
      await handle.trigger('keydown', { key, shiftKey })
      expect(handle.attributes('aria-valuenow')).toBe(width)
    }
    await wrapper.setProps({ columns: [id] })
    await wrapper.get('[role="separator"]').trigger('keydown', { key: 'ArrowRight' })
    await wrapper.setProps({ columns: [id, name, { key: 'new', label: 'New', width: 125, resizable: false }] })
    expect(wrapper.findAll('col').map(col => col.element.style.width)).toEqual(['44px', '88px', '300px', '125px'])
    expect(wrapper.findAll('[role="separator"]')).toHaveLength(2)
    for (const key of ['usage:1', 'accounts:2']) {
      await wrapper.setProps({ columnWidthStorageKey: key })
      expect(wrapper.get(separator).attributes('aria-valuenow')).toBe('180')
    }
    await wrapper.setProps({ columnWidthStorageKey: 'accounts:1' })
    expect(wrapper.get(separator).attributes('aria-valuenow')).toBe('300')
    wrapper.unmount()
  })

  it.each(['Escape', 'pointercancel', 'lostpointercapture', 'focus', 'blur', 'columns', 'mobile', 'unmount'])(
    'rolls back and releases capture on %s', async reason => {
      let breakpoint: ((event: { matches: boolean }) => void) | undefined
      vi.mocked(window.matchMedia).mockImplementation(query => ({
        matches: true, media: query,
        addEventListener: (_: string, listener: typeof breakpoint) => { breakpoint = listener },
        removeEventListener: vi.fn()
      }) as MediaQueryList)
      const wrapper = mountTable()
      const node = wrapper.get<HTMLElement>(separator).element
      const release = vi.fn()
      Object.assign(node, { setPointerCapture: vi.fn(), hasPointerCapture: () => true, releasePointerCapture: release })
      await pointer(node, 'pointerdown', 100)
      await pointer(window, 'pointermove', 140)
      if (reason === 'Escape') window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
      if (reason === 'pointercancel') await pointer(window, 'pointercancel', 140)
      if (reason === 'lostpointercapture') await pointer(node, reason, 140)
      if (reason === 'blur') window.dispatchEvent(new Event('blur'))
      if (reason === 'focus') node.blur()
      if (reason === 'columns') await wrapper.setProps({ columns: [id, name] })
      if (reason === 'mobile') breakpoint?.({ matches: false })
      if (reason === 'unmount') wrapper.unmount()
      await pointer(window, 'pointerup', 140)
      expect(release).toHaveBeenCalledWith(4)
      expect(localStorage.getItem('accounts:1')).toBeNull()
      if (reason !== 'unmount') {
        if (reason === 'mobile') {
          expect(wrapper.find('table').exists()).toBe(false)
          breakpoint?.({ matches: true })
          await nextTick()
        }
        expect(wrapper.get(separator).attributes('aria-valuenow')).toBe('180')
        expect(wrapper.classes()).not.toContain('resizing-columns')
        wrapper.unmount()
      }
    }
  )

  it.each([
    ['{', '180'], ['{"version":0,"widths":{"name":190}}', '180'],
    ['{"version":1,"widths":{"name":"NaN"}}', '180'], ['{"version":1,"widths":{"name":-1}}', '180'],
    ['{"version":1,"widths":{"name":1e999}}', '180'], ['{"version":1,"widths":{"name":9999}}', '300']
  ])('recovers from a malformed or out-of-range preference %s', (stored, expected) => {
    localStorage.setItem('accounts:1', stored)
    const wrapper = mountTable()
    expect(wrapper.get(separator).attributes('aria-valuenow')).toBe(expected)
    wrapper.unmount()
  })

  it('allows resizing when preference reads and writes both throw', async () => {
    const unavailable = () => { throw new Error('Storage unavailable') }
    const read = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(unavailable)
    const write = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(unavailable)
    try {
      const wrapper = mountTable()
      const handle = wrapper.get(separator)
      await handle.trigger('keydown', { key: 'ArrowRight' })
      expect(handle.attributes('aria-valuenow')).toBe('188')
      expect(write).toHaveBeenCalled()
      wrapper.unmount()
    } finally {
      read.mockRestore()
      write.mockRestore()
    }
  })
})
