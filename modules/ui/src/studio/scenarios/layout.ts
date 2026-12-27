import type { ElkNode, ElkPoint } from 'elkjs/lib/elk.bundled.js'
import type { Step } from './workflow'

export const width = 242
export const height = 98

function line(points: ElkPoint[]) {
  let path = 'M ' + points[0].x + ' ' + points[0].y
  for (let i = 1; i < points.length - 1; i++) {
    const point = points[i]
    const toward = (to: ElkPoint) => {
      const x = to.x - point.x,
        y = to.y - point.y
      const scale = Math.min(0.5, 16 / (Math.hypot(x, y) || 1))
      return [point.x + x * scale, point.y + y * scale].join(' ')
    }
    path +=
      ' L ' + toward(points[i - 1]) + ' Q ' + point.x + ' ' + point.y + ' ' + toward(points[i + 1])
  }
  const last = points[points.length - 1]
  return path + ' L ' + last.x + ' ' + last.y
}

// Match .edge at 100%. ELK needs the unscaled text box to avoid routing wires
// through labels. A character count cuts off even short labels such as «Иначе».
function measureLabel() {
  const ctx =
    typeof document === 'undefined' ? null : document.createElement('canvas').getContext('2d')
  if (ctx) ctx.font = '450 12px -apple-system, BlinkMacSystemFont, "Segoe UI", Arial, sans-serif'
  return (text: string) => {
    if (!text) return 0
    const pixels = ctx ? ctx.measureText(text).width : text.length * 9
    return Math.min(width, Math.ceil(pixels) + 20)
  }
}

export async function layout(steps: Map<string, Step>) {
  if (
    steps.size > 300 ||
    Array.from(steps.values()).reduce((n, node) => n + node.routes.length, 0) > 600
  ) {
    throw new Error('Graph exceeds interactive layout limit')
  }
  // The API orders blocks by ID. Traverse from the triggers before placing any disconnected nodes.
  const ordered = new Set(Array.from(steps.values()).filter((node) => node.entry))
  for (const node of ordered) {
    for (const route of node.routes) {
      const target = steps.get(route.target)
      if (target) ordered.add(target)
    }
  }
  for (const node of steps.values()) ordered.add(node)
  const nodes = Array.from(ordered)
  const ids = new Map(nodes.map((node, i) => [node.id, 'n' + i]))
  const edges = nodes.flatMap((node) =>
    node.routes
      .map((route, index) => ({
        index,
        from: node.id,
        to: route.target,
        text: node.routes.length > 1 || route.alwaysLabel ? route.label : '',
      }))
      .filter((link) => ids.has(link.to)),
  )
  const { default: Elk } = await import('elkjs/lib/elk.bundled.js')
  const labelWidth = measureLabel()
  const graph: ElkNode = {
    id: 'root',
    layoutOptions: {
      'elk.algorithm': 'layered',
      'elk.direction': 'DOWN',
      'elk.edgeRouting': 'ORTHOGONAL',
      'elk.layered.cycleBreaking.strategy': 'DEPTH_FIRST',
      'elk.spacing.nodeNode': '110',
      'elk.layered.spacing.nodeNodeBetweenLayers': '20',
      'elk.layered.spacing.edgeNodeBetweenLayers': '10',
      'elk.padding': '[top=0,left=0,bottom=0,right=0]',
    },
    children: nodes.map((node) => ({ id: ids.get(node.id)!, width, height })),
    edges: edges.map(({ from, to, text }, i) => ({
      id: 'e' + i,
      sources: [ids.get(from)!],
      targets: [ids.get(to)!],
      // Reserve the same transition slot on every link (20 + 26 + 20 = 66 px).
      // ELK ignores empty strings, so unlabeled links get a zero-width spacer.
      labels: [
        {
          text: text || ' ',
          width: Math.max(26, labelWidth(text) + 18),
          height: 26,
          layoutOptions: { 'elk.edgeLabels.inline': 'true' },
        },
      ],
    })),
  }
  const result: ElkNode = await new Elk().layout(graph)
  if (!result.width || !result.height || result.children?.length !== nodes.length)
    throw new Error('Layout unavailable')
  const cards = result.children.map((node) => {
    if (node.x == null || node.y == null) throw new Error('Missing coordinates')
    return { step: nodes[Number(node.id.slice(1))], x: node.x, y: node.y }
  })
  const wires = (result.edges ?? []).map((edge) => {
    const link = edges[Number(edge.id.slice(1))]
    const section = edge.sections?.[0]
    if (!section) throw new Error('Incomplete path')
    return {
      ...link,
      label: edge.labels?.[0],
      start: section.startPoint,
      path: line([section.startPoint, ...(section.bendPoints ?? []), section.endPoint]),
    }
  })
  return { width: result.width, height: result.height, cards, wires }
}
