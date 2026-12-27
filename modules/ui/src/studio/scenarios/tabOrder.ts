export function moveTab(ids: string[], from: number, to: number): string[] {
  if (from === to || !ids[from] || !ids[to]) return ids
  const next = ids.slice()
  next.splice(to, 0, ...next.splice(from, 1))
  return next
}

type Slot = { offsetLeft: number; offsetWidth: number }

export function tabPlacement(slots: ArrayLike<Slot>, from: number, delta: number) {
  // Offsets are measured before transforms, so an animated neighbour cannot
  // move its own threshold and toggle the insertion point on every frame.
  const source = slots[from]
  const last = slots[slots.length - 1]
  const start = source.offsetLeft
  const maxLeft = last.offsetLeft + last.offsetWidth - source.offsetWidth
  const left = Math.max(0, Math.min(start + delta, maxLeft))
  const dx = left - start
  let to = from
  while (dx > 0 && to + 1 < slots.length) {
    const next = slots[to + 1]
    if (left + source.offsetWidth < next.offsetLeft + next.offsetWidth / 2) break
    to++
  }
  while (dx < 0 && to > 0) {
    const previous = slots[to - 1]
    if (left > previous.offsetLeft + previous.offsetWidth / 2) break
    to--
  }
  const gap =
    slots.length > 1 ? slots[1].offsetLeft - slots[0].offsetLeft - slots[0].offsetWidth : 0
  const shift = (source.offsetWidth + gap) * Math.sign(from - to)
  return { from, to, dx, shift }
}

export function tabOffset(index: number, preview: ReturnType<typeof tabPlacement> | null) {
  if (!preview) return 0
  const { from, to, dx, shift } = preview
  if (index === from) return dx
  if (index >= Math.min(from, to) && index <= Math.max(from, to)) return shift
  return 0
}
