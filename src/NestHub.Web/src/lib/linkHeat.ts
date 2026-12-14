/**
 * 热度加权：点击数按访问时间衰减（半衰期 14 天），返回 >= 0 的热度值。
 * 独立拆出以保持门户首屏主包轻量，不提前引入完整拼音表。
 */
export function heatScore(clickCount: number, lastVisitedAt?: string | null, now = Date.now()): number {
  if (!clickCount || clickCount <= 0) return 0
  let decay = 0.3
  if (lastVisitedAt) {
    const visited = Date.parse(lastVisitedAt)
    if (Number.isFinite(visited)) {
      const ageDays = Math.max(0, (now - visited) / 86_400_000)
      decay = Math.max(0.05, Math.pow(0.5, ageDays / 14))
    }
  }
  return clickCount * decay
}
