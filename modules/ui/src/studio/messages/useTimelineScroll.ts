import { useLayoutEffect, useRef, useState } from 'react'

type Anchor = { item: HTMLElement; offset: number }

function firstVisible(container: HTMLElement) {
  const entries = container.querySelectorAll<HTMLElement>('[data-message]')
  let low = 0
  let high = entries.length
  while (low < high) {
    const mid = Math.floor((low + high) / 2)
    const item = entries[mid]
    if (item.offsetTop + item.offsetHeight <= container.scrollTop) low = mid + 1
    else high = mid
  }
  return entries[low]
}

export function useTimelineScroll() {
  const viewport = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const [day, setDay] = useState({ label: '', visible: false })
  const [showLatest, setShowLatest] = useState(false)
  const anchor = useRef<Anchor | null>(null)

  function remember(force = false) {
    const box = viewport.current
    if (!box) return
    const remaining = box.scrollHeight - box.scrollTop - box.clientHeight
    const item = force || remaining > 30 ? firstVisible(box) : null
    anchor.current = item ? { item, offset: item.offsetTop - box.scrollTop } : null
    setShowLatest(remaining > box.clientHeight / 2)
  }

  useLayoutEffect(() => {
    const box = viewport.current
    const feed = content.current
    if (!box || !feed) return
    let timer: number | undefined
    let restored = -1
    let viewportHeight = 0
    let contentHeight = 0

    function restore() {
      if (!box || !box.clientHeight) return
      const previous = anchor.current
      if (!previous || !box.contains(previous.item)) {
        box.scrollTop = box.scrollHeight
      } else {
        box.scrollTop = previous.item.offsetTop - previous.offset
      }
      viewportHeight = box.clientHeight
      contentHeight = box.scrollHeight
      restored = box.scrollTop
      setShowLatest(box.scrollHeight - box.scrollTop - box.clientHeight > box.clientHeight / 2)
    }

    function hideDay() {
      setDay((current) => (current.visible ? { ...current, visible: false } : current))
    }

    function onScroll() {
      if (!box || box.scrollTop === restored) return
      // Browsers may clamp scrollTop when the composer shrinks, before
      // ResizeObserver runs. Keep the reading position from before that resize.
      if (box.clientHeight !== viewportHeight || box.scrollHeight !== contentHeight) return
      restored = -1
      remember()
      const markers = box.querySelectorAll<HTMLElement>('[data-day]')
      let label = ''
      for (let i = markers.length - 1; i >= 0; i--) {
        if (markers[i].offsetTop < box.scrollTop - 15) {
          label = markers[i].textContent ?? ''
          break
        }
      }
      window.clearTimeout(timer)
      if (!label) return hideDay()
      setDay((current) =>
        current.visible && current.label === label ? current : { label, visible: true },
      )
      timer = window.setTimeout(hideDay, 1100)
    }

    restore()
    const observer = new ResizeObserver(restore)
    observer.observe(feed)
    observer.observe(box)
    box.addEventListener('scroll', onScroll, { passive: true })
    return () => {
      observer.disconnect()
      box.removeEventListener('scroll', onScroll)
      window.clearTimeout(timer)
    }
  }, [])

  return {
    viewport,
    content,
    day,
    showLatest,
    beforePrepend: () => remember(true),
    goToLatest: () => {
      anchor.current = null
      const box = viewport.current
      if (box) box.scrollTop = box.scrollHeight
    },
  }
}
