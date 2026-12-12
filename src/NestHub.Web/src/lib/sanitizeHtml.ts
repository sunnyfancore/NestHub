const allowed = new Set(['a', 'p', 'br', 'span', 'strong', 'b', 'em', 'i', 'small', 'code'])
const discard = new Set(['script', 'style', 'iframe', 'img', 'object', 'embed', 'template', 'noscript'])

function copyLink(source: Element, target: HTMLElement) {
  const href = source.getAttribute('href')
  if (!href) return
  try {
    const url = new URL(href)
    if (!['http:', 'https:', 'mailto:'].includes(url.protocol)) return
    target.setAttribute('href', url.href)
  } catch {
    return
  }
  const destination = source.getAttribute('target')?.toLowerCase()
  if (destination === '_blank' || destination === '_self') target.setAttribute('target', destination)
  const rel = source.getAttribute('rel')
  if (destination === '_blank') target.setAttribute('rel', 'noopener noreferrer')
  else if (rel) target.setAttribute('rel', rel)
}

/** 从解析后的文本和白名单标签重建页脚，禁止原始节点及其属性进入页面。 */
export function sanitizeHtml(html: string): string {
  if (!html) return ''
  const doc = new DOMParser().parseFromString(html, 'text/html')
  const output = doc.createElement('div')

  function copyChildren(source: Element, target: HTMLElement) {
    for (const node of source.childNodes) {
      if (node.nodeType === Node.TEXT_NODE) {
        target.append(node.textContent || '')
        continue
      }
      if (!(node instanceof Element) || node.namespaceURI !== 'http://www.w3.org/1999/xhtml') continue
      const tag = node.localName
      if (discard.has(tag)) continue
      if (!allowed.has(tag)) {
        copyChildren(node, target)
        continue
      }
      const element = doc.createElement(tag)
      if (tag === 'a') copyLink(node, element)
      copyChildren(node, element)
      target.append(element)
    }
  }

  copyChildren(doc.body, output)
  return output.innerHTML
}
