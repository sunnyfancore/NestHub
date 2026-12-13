import { onBeforeUnmount, onMounted, ref } from 'vue'

const WEEKDAYS = ['星期日', '星期一', '星期二', '星期三', '星期四', '星期五', '星期六'] as const

function formatNow() {
  const now = new Date()
  const hours = now.getHours()
  const minutes = String(now.getMinutes()).padStart(2, '0')
  const hh = String(hours).padStart(2, '0')
  const month = now.getMonth() + 1
  const day = now.getDate()
  const weekday = WEEKDAYS[now.getDay()]
  const greeting =
    hours < 6 ? '夜深了' : hours < 11 ? '早上好' : hours < 14 ? '中午好' : hours < 18 ? '下午好' : '晚上好'
  return {
    timeText: `${hh}:${minutes}`,
    dateText: `${month}月${day}日 ${weekday}`,
    greeting,
  }
}

/** 轻量时钟：按整分钟对齐刷新，页面隐藏时暂停，避免无谓重绘与耗电。 */
export function useClock() {
  const initial = formatNow()
  const timeText = ref(initial.timeText)
  const dateText = ref(initial.dateText)
  const greeting = ref(initial.greeting)

  let timer: ReturnType<typeof setTimeout> | null = null

  function clear() {
    if (timer !== null) {
      clearTimeout(timer)
      timer = null
    }
  }

  function tick() {
    const next = formatNow()
    timeText.value = next.timeText
    dateText.value = next.dateText
    greeting.value = next.greeting
    clear()
    if (typeof document !== 'undefined' && document.hidden) return
    const msToNextMinute = (60 - new Date().getSeconds()) * 1000 - new Date().getMilliseconds() + 50
    timer = setTimeout(tick, Math.max(250, msToNextMinute))
  }

  function handleVisibility() {
    if (document.hidden) clear()
    else tick()
  }

  onMounted(() => {
    tick()
    document.addEventListener('visibilitychange', handleVisibility)
  })

  onBeforeUnmount(() => {
    clear()
    document.removeEventListener('visibilitychange', handleVisibility)
  })

  return { timeText, dateText, greeting }
}
