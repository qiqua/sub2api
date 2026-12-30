import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AccountTestModal from '../AccountTestModal.vue'

const { getAvailableModels, copyToClipboard } = vi.hoisted(() => ({
  getAvailableModels: vi.fn(),
  copyToClipboard: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      getAvailableModels
    }
  }
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  const messages: Record<string, string> = {
    'admin.accounts.imagePromptDefault': 'Generate a cute orange cat astronaut sticker on a clean pastel background.'
  }
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, string | number>) => {
        if (key === 'admin.accounts.imageReceived' && params?.count) {
          return `received-${params.count}`
        }
        if (key === 'admin.accounts.imagePreviewAlt' && params?.index) {
          return `test-image-${params.index}`
        }
        return messages[key] || key
      }
    })
  }
})

function createStreamResponse(lines: string[]) {
  const encoder = new TextEncoder()
  const chunks = lines.map((line) => encoder.encode(line))
  let index = 0

  return {
    ok: true,
    body: {
      getReader: () => ({
        read: vi.fn().mockImplementation(async () => {
          if (index < chunks.length) {
            return { done: false, value: chunks[index++] }
          }
          return { done: true, value: undefined }
        })
      })
    }
  } as Response
}

function mountModal(account: Record<string, unknown> = {
  id: 42,
  name: 'Gemini Image Test',
  platform: 'gemini',
  type: 'apikey',
  status: 'active'
}) {
  return mount(AccountTestModal, {
    props: {
      show: false,
      account
    } as any,
    global: {
      stubs: {
        BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
        Select: {
          props: ['modelValue', 'options', 'valueKey', 'labelKey', 'creatable'],
          emits: ['update:modelValue'],
          template: `<select :value="modelValue" :data-creatable="creatable" @change="$emit('update:modelValue', $event.target.value)">
            <option v-for="option in options" :key="option[valueKey || 'value']" :disabled="option.disabled"
              :value="option[valueKey || 'value']">{{ option[labelKey || 'label'] }}</option></select>`
        },
        TextArea: {
          props: ['modelValue'],
          emits: ['update:modelValue'],
          template: '<textarea class="textarea-stub" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />'
        },
        Icon: true
      }
    }
  })
}

describe('AccountTestModal', () => {
  beforeEach(() => {
    getAvailableModels.mockResolvedValue([
      { id: 'gemini-2.0-flash', display_name: 'Gemini 2.0 Flash' },
      { id: 'gemini-2.5-flash-image', display_name: 'Gemini 2.5 Flash Image' },
      { id: 'gemini-3.1-flash-image', display_name: 'Gemini 3.1 Flash Image' }
    ])
    copyToClipboard.mockReset()
    Object.defineProperty(globalThis, 'localStorage', {
      value: {
        getItem: vi.fn((key: string) => (key === 'auth_token' ? 'test-token' : null)),
        setItem: vi.fn(),
        removeItem: vi.fn(),
        clear: vi.fn()
      },
      configurable: true
    })
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_start","model":"gemini-2.5-flash-image"}\n',
        'data: {"type":"image","image_url":"data:image/png;base64,QUJD","mime_type":"image/png"}\n',
        'data: {"type":"test_complete","success":true}\n'
      ])
    ) as any
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('gemini 图片模型测试会携带提示词并渲染图片预览', async () => {
    const wrapper = mountModal()
    await wrapper.setProps({ show: true })
    await flushPromises()

    const promptInput = wrapper.find('textarea.textarea-stub')
    expect(promptInput.exists()).toBe(true)
    await promptInput.setValue('draw a tiny orange cat astronaut')

    const buttons = wrapper.findAll('button')
    const startButton = buttons.find((button) => button.text().includes('admin.accounts.startTest'))
    expect(startButton).toBeTruthy()

    await startButton!.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toEqual({
      model_id: 'gemini-3.1-flash-image',
      prompt: 'draw a tiny orange cat astronaut'
    })

    const preview = wrapper.find('img[alt="test-image-1"]')
    expect(preview.exists()).toBe(true)
    expect(preview.attributes('src')).toBe('data:image/png;base64,QUJD')
  })

  it('grok 账号测试默认选择 Grok 模型', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'grok-4.3', display_name: 'Grok 4.3' },
      { id: 'grok-build-0.1', display_name: 'Grok Build 0.1' }
    ])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_start","model":"grok-4.3"}\n',
        'data: {"type":"content","text":"ok"}\n',
        'data: {"type":"test_complete","success":true}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 13,
      name: 'Grok Account',
      platform: 'grok',
      type: 'oauth',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    const buttons = wrapper.findAll('button')
    const startButton = buttons.find((button) => button.text().includes('admin.accounts.startTest'))
    expect(startButton).toBeTruthy()

    await startButton!.trigger('click')
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toEqual({
      model_id: 'grok-4.3',
      prompt: '',
      mode: 'text'
    })
  })

  it('OpenAI Compact 探测会携带 compact 测试模式', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'gpt-5.4', display_name: 'GPT-5.4' }
    ])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_complete","success":true}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 42,
      name: 'OpenAI OAuth',
      platform: 'openai',
      type: 'oauth',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    await wrapper.get('select[id$="-mode"]').setValue('compact')
    await wrapper.get('button:last-child').trigger('click')
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toMatchObject({
      model_id: 'gpt-5.4',
      prompt: '',
      mode: 'compact'
    })
  })

  it('Anthropic Pelican 测试会携带题目和 pelican mode', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'claude-sonnet-4-6', display_name: 'Claude Sonnet 4.6' }
    ])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_complete","success":true}\n'
      ])
    )

    const wrapper = mountModal({
      id: 42,
      name: 'Claude OAuth',
      platform: 'anthropic',
      type: 'oauth',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    await wrapper.get('select[id$="-mode"]').setValue('pelican')
    await wrapper.get('textarea[id$="-prompt"]').setValue('draw the custom pelican animation')
    await wrapper.get('button:last-child').trigger('click')
    await flushPromises()

    const fetchCall = vi.mocked(global.fetch).mock.calls[0]
    expect(fetchCall).toBeDefined()
    if (!fetchCall) throw new Error('expected Pelican test request')
    const request = fetchCall[1]
    expect(request).toBeDefined()
    if (!request) throw new Error('expected Pelican test request options')
    expect(JSON.parse(String(request.body))).toMatchObject({
      model_id: 'claude-sonnet-4-6',
      prompt: 'draw the custom pelican animation',
      mode: 'pelican'
    })
  })

  it.each(['openai', 'anthropic', 'kimi', 'deepseek', 'minimax', 'zhipu', 'gemini', 'antigravity', 'grok', 'opencode_go', 'command_code', 'cline', 'custom-provider'])(
    'sends both manual modes from the %s controls and clears stale answers', async platform => {
      getAvailableModels.mockResolvedValue(['gpt-image-1', 'chat-a', 'chat-b'].map(id => ({ id, display_name: id })))
      vi.mocked(global.fetch).mockImplementation(async () => createStreamResponse([
        'data: {"type":"content","text":"<svg>source</svg>"}\n',
        'data: {"type":"test_complete","success":true}\n'
      ]))
      const wrapper = mountModal({ id: 8, name: platform, platform, type: 'apikey' })
      await wrapper.setProps({ show: true })
      await flushPromises()
      const mode = wrapper.get('select[id$="-mode"]')
      await mode.setValue('tihu')
      const model = wrapper.get('select[id$="-model"]')
      expect(model.attributes('data-creatable')).toBe('false')
      expect(model.find('option[value="gpt-image-1"]').exists()).toBe(false)
      const answer = wrapper.get('textarea[id$="-answer"]')
      expect((answer.element as HTMLTextAreaElement).value).toBe('17')
      await answer.setValue('  24 ')
      await wrapper.get('textarea[id$="-prompt"]').setValue('  6 × 4? ')
      const run = wrapper.get('button:last-child')
      await run.trigger('click')
      await flushPromises()
      expect(JSON.parse(String(vi.mocked(global.fetch).mock.calls[0][1]?.body))).toEqual({
        mode: 'tihu', model_id: 'chat-a', prompt: '6 × 4?', expected_answer: '24'
      })
      expect(wrapper.text()).toContain('<svg>source</svg>')
      expect(wrapper.find('svg').exists()).toBe(false)
      await model.setValue('chat-b')
      expect(wrapper.text()).not.toContain('<svg>source</svg>')
      expect((answer.element as HTMLTextAreaElement).value.trim()).toBe('24')
      expect((wrapper.get('textarea[id$="-prompt"]').element as HTMLTextAreaElement).value.trim()).toBe('6 × 4?')
      await mode.setValue('pelican')
      expect(model.attributes('data-creatable')).toBe('false')
      expect(wrapper.find('textarea[id$="-answer"]').exists()).toBe(false)
      await wrapper.get('textarea[id$="-prompt"]').setValue('Return SVG')
      await run.trigger('click')
      await flushPromises()
      expect(JSON.parse(String(vi.mocked(global.fetch).mock.calls[1][1]?.body))).toEqual({
        mode: 'pelican', model_id: 'chat-b', prompt: 'Return SVG'
      })
    }
  )

  it('disables both manual modes on a media-only catalog and keeps Grok image tests available', async () => {
    getAvailableModels.mockResolvedValue([{ id: 'grok-imagine-image', display_name: 'Image' }])
    const wrapper = mountModal({ id: 9, name: 'Grok', platform: 'grok', type: 'oauth' })
    await wrapper.setProps({ show: true })
    await flushPromises()
    const mode = wrapper.get('select[id$="-mode"]')
    for (const value of ['tihu', 'pelican']) expect(mode.get(`option[value="${value}"]`).attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('admin.accounts.manual.onlyMedia')
    await mode.setValue('image')
    await wrapper.get('textarea').setValue('draw a bird')
    await wrapper.get('button:last-child').trigger('click')
    expect(JSON.parse(String(vi.mocked(global.fetch).mock.calls[0][1]?.body))).toEqual({
      model_id: 'grok-imagine-image', mode: 'image', prompt: 'draw a bird'
    })
  })

  it('requires a valid TypeSafe choice set and blocks generation for the classifier', async () => {
    getAvailableModels.mockResolvedValue([{ id: 'jev-latest', display_name: 'Jev' }])
    const wrapper = mountModal({ id: 10, name: 'Jev', platform: 'typesafe', type: 'apikey' })
    await wrapper.setProps({ show: true })
    await flushPromises()
    const mode = wrapper.get('select[id$="-mode"]')
    const run = wrapper.get('button:last-child')
    await mode.setValue('tihu')
    const choices = wrapper.get('textarea[id$="-choices"]')
    for (const invalid of ['17', '17\n17', '14\n19', `17\n${'糖'.repeat(43)}`, Array.from({ length: 33 }, (_, i) => i).join('\n')]) {
      await choices.setValue(invalid)
      expect(run.attributes('disabled')).toBeDefined()
    }
    await choices.setValue('17\n 19')
    await run.trigger('click')
    await flushPromises()
    expect(JSON.parse(String(vi.mocked(global.fetch).mock.calls[0][1]?.body))).toMatchObject({
      model_id: 'jev-latest', mode: 'tihu', expected_answer: '17', answer_choices: ['17', '19']
    })
    await mode.setValue('pelican')
    expect(wrapper.text()).toContain('admin.accounts.manual.classifier')
    expect(run.attributes('disabled')).toBeDefined()
  })

  it('validates UTF-8 byte boundaries and requires a reference for an edited question', async () => {
    const wrapper = mountModal()
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.get('select[id$="-mode"]').setValue('tihu')
    const prompt = wrapper.get('textarea[id$="-prompt"]')
    const answer = wrapper.get('textarea[id$="-answer"]')
    const run = wrapper.get('button:last-child')
    await prompt.setValue('糖'.repeat(5462))
    expect(run.attributes('disabled')).toBeDefined()
    await prompt.setValue('糖'.repeat(5461) + 'a')
    await answer.setValue(' ')
    expect(run.attributes('disabled')).toBeDefined()
    await answer.setValue('糖'.repeat(342))
    expect(run.attributes('disabled')).toBeDefined()
    await answer.setValue('糖'.repeat(341) + 'a')
    expect(run.attributes('disabled')).toBeUndefined()
  })

  it('ignores a previous account catalog that finishes after the account changes', async () => {
    const oldCatalog = new EventTarget()
    getAvailableModels.mockImplementationOnce(() => new Promise(resolve => {
      oldCatalog.addEventListener('ready', () => resolve([{ id: 'gemini-2.5-flash-image', display_name: 'Old model' }]), { once: true })
    }))
    getAvailableModels.mockResolvedValueOnce([{ id: 'jev-latest', display_name: 'Jev' }])
    const wrapper = mountModal()
    await wrapper.setProps({ show: true })
    await wrapper.setProps({ account: { ...wrapper.props('account')!, id: 33, platform: 'typesafe' } })
    await flushPromises()
    oldCatalog.dispatchEvent(new Event('ready'))
    await flushPromises()
    const model = wrapper.get('select[id$="-model"]')
    expect((model.element as HTMLSelectElement).value).toBe('jev-latest')
    expect(model.text()).not.toContain('Old model')
  })

  it.each([
    [['data: {"type":"error","error":"reference mismatch"}\n', 'data: {"type":"test_complete","success":true}\n'], 'reference mismatch'],
    [[], 'admin.accounts.manual.incomplete']
  ] as const)('reports a failed or incomplete stream and preserves its content', async (events, error) => {
    vi.mocked(global.fetch).mockResolvedValue(createStreamResponse(['data: {"type":"content","text":"18"}\n', ...events]))
    const wrapper = mountModal()
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.get('select[id$="-mode"]').setValue('tihu')
    await wrapper.get('button:last-child').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe(error)
    expect(wrapper.text()).toContain('18')
    expect(wrapper.text()).not.toContain('admin.accounts.manual.passed')
  })

  it('shows the catalog error without the empty-list hint when model discovery fails', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    getAvailableModels.mockRejectedValueOnce(new Error('Model discovery failed'))
    const wrapper = mountModal()
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.accounts.manual.catalogError')
    expect(wrapper.text()).not.toContain('admin.accounts.emptyTestModelsHint')
    expect(wrapper.text()).not.toContain('admin.accounts.manual.catalogEmpty')
    wrapper.unmount()
  })

  it('上游模型列表为空时展示提示，并支持手动输入 OpenAI 图片模型直接测试', async () => {
    getAvailableModels.mockResolvedValue([])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_start","model":"gpt-image-2.6-sunburst"}\n',
        'data: {"type":"image","image_url":"data:image/png;base64,QUJD","mime_type":"image/png"}\n',
        'data: {"type":"test_complete","success":true}\n'
      ])
    ) as any

    const wrapper = mount(AccountTestModal, {
      props: {
        show: false,
        account: {
          id: 99,
          name: 'OpenAI APIKey Passthrough',
          platform: 'openai',
          type: 'apikey',
          status: 'active'
        }
      } as any,
      global: {
        stubs: {
          BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
          TextArea: {
            props: ['modelValue'],
            emits: ['update:modelValue'],
            template: '<textarea class="textarea-stub" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />'
          },
          Icon: true
        }
      }
    })

    await wrapper.setProps({ show: true })
    await flushPromises()

    expect(wrapper.text()).toContain('admin.accounts.emptyTestModelsHint')
    expect(wrapper.text()).not.toContain('admin.accounts.manual.catalogEmpty')

    const startButton = wrapper.findAll('button').find((btn) => btn.text().includes('admin.accounts.startTest'))!
    expect(startButton.attributes('disabled')).toBeDefined()

    // 打开模型下拉框并手动输入图片模型 ID
    await wrapper.get('button[id$="-model"]').trigger('click')
    await flushPromises()

    const searchInput = document.body.querySelector<HTMLInputElement>('.select-search-input')
    expect(searchInput).not.toBeNull()
    searchInput!.value = 'gpt-image-2.6-sunburst'
    searchInput!.dispatchEvent(new Event('input'))
    await flushPromises()

    const creatableOption = document.body.querySelector<HTMLElement>('.select-option')
    expect(creatableOption).not.toBeNull()
    creatableOption!.click()
    await flushPromises()

    // 选中 gpt-image-* 后出现生图提示词输入框并解锁开始测试按钮
    const promptInput = wrapper.find('textarea.textarea-stub')
    expect(promptInput.exists()).toBe(true)
    await promptInput.setValue('draw a sunburst poster')
    expect(startButton.attributes('disabled')).toBeUndefined()

    await startButton.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toEqual({
      model_id: 'gpt-image-2.6-sunburst',
      prompt: 'draw a sunburst poster',
      mode: 'default'
    })

    wrapper.unmount()
    document.body.innerHTML = ''
  })
})
