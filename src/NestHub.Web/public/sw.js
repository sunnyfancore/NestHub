/*
 * NestHub 轻量 Service Worker（零依赖）。
 * - /assets/*、/favicon.svg、/manifest.webmanifest：缓存优先。
 * - 页面导航：网络优先，离线时回退到缓存的应用壳（根路径 index.html）。
 * - 绝不缓存 /api/* 与 /uploads/*：书签数据只由前端按租户隔离的 localStorage 快照承载，避免账号间串号。
 */
const CACHE_PREFIX = 'nesthub-shell-'
const CACHE_NAME = `${CACHE_PREFIX}v1`
const SHELL_KEY = '/index.html'
const STATIC_FILES = ['/favicon.svg', '/manifest.webmanifest']
const MAX_ASSET_ENTRIES = 160

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(CACHE_NAME)
      .then(async (cache) => {
        await Promise.all(STATIC_FILES.map((file) => cache.add(file).catch(() => {})))
        const shell = await fetch('/', { cache: 'no-cache', credentials: 'same-origin' }).catch(() => null)
        if (isHtml(shell)) await cache.put(SHELL_KEY, shell)
      })
      .then(() => self.skipWaiting()),
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) => Promise.all(names.filter((name) => name.startsWith(CACHE_PREFIX) && name !== CACHE_NAME).map((name) => caches.delete(name))))
      .then(() => self.clients.claim()),
  )
})

self.addEventListener('fetch', (event) => {
  const { request } = event
  if (request.method !== 'GET' || request.headers.has('range')) return
  const url = new URL(request.url)
  if (url.origin !== self.location.origin || isPrivatePath(url.pathname)) return
  if (request.mode === 'navigate') {
    event.respondWith(networkFirstNavigation(request, url))
    return
  }
  if (url.pathname.startsWith('/assets/') || STATIC_FILES.includes(url.pathname)) {
    event.respondWith(cacheFirst(request, url))
  }
})

function isPrivatePath(pathname) {
  return pathname === '/api' || pathname.startsWith('/api/') || pathname === '/uploads' || pathname.startsWith('/uploads/') || pathname === '/sw.js'
}

function isHtml(response) {
  return Boolean(response && response.ok && response.type === 'basic' && (response.headers.get('content-type') || '').includes('text/html'))
}

/** 网络优先；只用根路径的成功响应刷新应用壳，其它路由离线时同样回退到该应用壳。 */
async function networkFirstNavigation(request, url) {
  try {
    const response = await fetch(request)
    if (url.pathname === '/' && isHtml(response)) {
      const copy = response.clone()
      caches.open(CACHE_NAME).then((cache) => cache.put(SHELL_KEY, copy)).catch(() => {})
    }
    return response
  } catch (error) {
    const cached = await caches.match(SHELL_KEY)
    if (cached) return cached
    throw error
  }
}

async function cacheFirst(request, url) {
  const cache = await caches.open(CACHE_NAME)
  const cached = await cache.match(request, { ignoreSearch: !url.pathname.startsWith('/assets/') })
  if (cached) return cached
  const response = await fetch(request)
  if (response.ok && response.type === 'basic') {
    await cache.put(request, response.clone()).catch(() => {})
    if (url.pathname.startsWith('/assets/')) void trimAssets(cache)
  }
  return response
}

/** 带哈希的旧版本资源会随发布累积，这里按插入顺序淘汰最早的条目。 */
async function trimAssets(cache) {
  const keys = (await cache.keys()).filter((key) => new URL(key.url).pathname.startsWith('/assets/'))
  const overflow = keys.length - MAX_ASSET_ENTRIES
  for (let index = 0; index < overflow; index++) await cache.delete(keys[index])
}
