/**
 * [INPUT]: 依赖 ./types 的 ChatSession 与 PromptPreset 类型
 * [OUTPUT]: 导出按用户 ID 隔离的 IndexedDB 会话存取与 localStorage 提示词预设存储函数
 * [POS]: views/user/chat 的纯前端本地持久化层，避免聊天记录与图片上送服务端数据库
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import type { ChatSession, PromptPreset } from './types'

const DB_NAME = 'sub2api_chat_studio_v1'
const STORE_NAME = 'sessions'
const DB_VERSION = 1

let dbPromise: Promise<IDBDatabase | null> | null = null

function openDB(): Promise<IDBDatabase | null> {
  if (typeof indexedDB === 'undefined') return Promise.resolve(null)
  if (!dbPromise) {
    dbPromise = new Promise((resolve) => {
      try {
        const req = indexedDB.open(DB_NAME, DB_VERSION)
        req.onupgradeneeded = () => {
          const db = req.result
          if (!db.objectStoreNames.contains(STORE_NAME)) {
            db.createObjectStore(STORE_NAME, { keyPath: 'storageKey' })
          }
        }
        req.onsuccess = () => {
          const db = req.result
          db.onversionchange = () => {
            db.close()
            dbPromise = null
          }
          db.onclose = () => {
            dbPromise = null
          }
          resolve(db)
        }
        req.onerror = () => {
          dbPromise = null
          resolve(null)
        }
        req.onblocked = () => {
          dbPromise = null
          resolve(null)
        }
      } catch {
        dbPromise = null
        resolve(null)
      }
    })
  }
  return dbPromise
}

function makeKey(userId: number | string, sessionId: string): string {
  return `${userId}:${sessionId}`
}

export function sortSessions(sessions: ChatSession[]): ChatSession[] {
  return [...sessions].sort((a, b) => {
    const pa = a.pinned ? 1 : 0
    const pb = b.pinned ? 1 : 0
    if (pa !== pb) return pb - pa
    return b.updatedAt - a.updatedAt
  })
}

export async function loadSessions(userId: number | string): Promise<ChatSession[]> {
  const db = await openDB()
  if (!db) return []
  const prefix = `${userId}:`
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readonly')
      const store = tx.objectStore(STORE_NAME)
      const range =
        typeof IDBKeyRange !== 'undefined'
          ? IDBKeyRange.bound(prefix, `${prefix}\uffff`)
          : undefined
      const req = range ? store.getAll(range) : store.getAll()
      req.onsuccess = () => {
        const rows = (req.result || []) as Array<{ storageKey: string; session: ChatSession }>
        const list = rows
          .filter((r) => typeof r.storageKey === 'string' && r.storageKey.startsWith(prefix) && r.session)
          .map((r) => r.session)
        resolve(sortSessions(list))
      }
      req.onerror = () => resolve([])
      tx.onabort = () => resolve([])
    } catch {
      resolve([])
    }
  })
}

export async function saveSession(userId: number | string, session: ChatSession): Promise<void> {
  const db = await openDB()
  if (!db) return
  const plain: ChatSession = JSON.parse(JSON.stringify(session))
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readwrite')
      tx.objectStore(STORE_NAME).put({
        storageKey: makeKey(userId, plain.id),
        session: plain
      })
      tx.oncomplete = () => resolve()
      tx.onerror = () => resolve()
      tx.onabort = () => resolve()
    } catch {
      resolve()
    }
  })
}

export async function deleteSession(userId: number | string, sessionId: string): Promise<void> {
  const db = await openDB()
  if (!db) return
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(STORE_NAME, 'readwrite')
      tx.objectStore(STORE_NAME).delete(makeKey(userId, sessionId))
      tx.oncomplete = () => resolve()
      tx.onerror = () => resolve()
      tx.onabort = () => resolve()
    } catch {
      resolve()
    }
  })
}

function presetsStorageKey(userId: number | string): string {
  return `sub2api_chat_prompt_presets_v1:${userId}`
}

export function loadCustomPresets(userId: number | string): PromptPreset[] {
  try {
    const raw = localStorage.getItem(presetsStorageKey(userId))
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter(
      (item): item is PromptPreset =>
        Boolean(item && typeof item.id === 'string' && typeof item.title === 'string' && typeof item.prompt === 'string')
    )
  } catch {
    return []
  }
}

export function saveCustomPresets(userId: number | string, presets: PromptPreset[]): void {
  try {
    localStorage.setItem(presetsStorageKey(userId), JSON.stringify(presets))
  } catch {
    // 忽略浏览器配额满异常
  }
}
