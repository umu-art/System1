import { useMemo, useState, type ReactNode } from 'react'
import { Button, JsonViewer, MermaidDiagram } from '@/components/ui'
import { buildWorkflowMermaid } from './mermaid-builders'

type Meta = Record<string, unknown>
type Node = { id: string; type: string; metadata: Meta }
type Setting = { title?: string; block: string; field: string; default?: unknown }
type Definition = { name: string; version: number; title?: string; description: string; ports: string[]
  blocks: Node[]; settings?: Record<string, Setting>; inputs?: Record<string, string>; outputs?: Record<string, unknown> }

function record(v: unknown): v is Meta {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}
function definition(node?: Node | null): Definition | undefined {
  const d = node?.metadata.definition
  if (!record(d) || typeof d.name !== 'string' || !Array.isArray(d.blocks) || !Array.isArray(d.ports)) return
  if (!d.blocks.every(n => record(n) && typeof n.id === 'string' && typeof n.type === 'string' && record(n.metadata))) return
  return d as Definition
}
function settings(node: Node, d: Definition) {
  const values = record(node.metadata.settings) ? node.metadata.settings : {}
  return Object.entries(d.settings ?? {}).filter(([, s]) => record(s) && typeof s.field === 'string')
    .map(([key, s]) => ({ ...s, key, value: Object.hasOwn(values, key) ? values[key] : s.default }))
}
function internalNodes(node: Node, d: Definition) {
  const nodes = structuredClone(d.blocks)
  for (const s of settings(node, d)) {
    const target = nodes.find(n => n.id === s.block)
    if (!target || !s.field.startsWith('/')) continue
    const keys = s.field.slice(1).split('/').map(k => k.replace(/~1/g, '/').replace(/~0/g, '~'))
    if (keys.some(k => ['__proto__', 'prototype', 'constructor'].includes(k))) continue
    let obj: unknown = target.metadata
    for (const k of keys.slice(0, -1)) obj = obj && typeof obj === 'object' ? (obj as Meta)[k] : undefined
    if (obj && typeof obj === 'object') (obj as Meta)[keys[keys.length - 1]] = s.value
  }
  return nodes.concat(d.ports.map(port => ({ id: '@' + port, type: 'return', metadata: {} })))
}
function show(value: unknown) { return typeof value === 'string' ? value : JSON.stringify(value) }

function Level({ node, open }: { node: Node; open: (id: string) => void }) {
  const d = definition(node)!
  const nodes = useMemo(() => internalNodes(node, d), [node, d])
  const [selectedId, setSelected] = useState<string>()
  const graph = useMemo(() => buildWorkflowMermaid({
    blocks: nodes.map(n => ({ ...n, metadata: JSON.stringify(n.metadata) })),
    direction: 'TD', selectedBlockId: selectedId ?? null, showButtonTransitions: true,
  }), [nodes, selectedId])
  const selected = nodes.find(n => n.id === selectedId)
  const nested = definition(selected)
  return <section className="space-y-3">
    <MermaidDiagram code={graph.code} title={d.title || d.name}
      onNodeClick={id => setSelected(graph.nodeMap.get(id)?.id)} />
    {selected && <div className="space-y-2">
      {nested ? <Interface node={selected} onOpen={() => open(selected.id)} />
        : <JsonViewer title={selected.id} data={selected.metadata} />}
      {settings(node, d).filter(s => s.block === selected.id).map(s =>
        <p className="text-xs text-secondary" key={s.key}>{node.id}.{s.key} → {s.block}{s.field}</p>)}
    </div>}
  </section>
}

function Interface({ node, onOpen }: { node: Node; onOpen: () => void }) {
  const d = definition(node)!
  return <section className="space-y-2 rounded-lg border border-border p-3">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h4 className="text-sm font-medium">{d.title || d.name} · v{d.version}</h4>
      <Button type="button" size="sm" variant="outline" onClick={onOpen}>Открыть компонент</Button>
    </div>
    <p className="text-xs text-secondary">{d.description}</p>
    <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
      {settings(node, d).map(s => <div key={s.key} className="contents"><dt>{s.title || s.key}</dt><dd>{show(s.value)}</dd></div>)}
      {Object.entries(d.inputs ?? {}).map(([key, type]) => <div key={'arg:' + key} className="contents">
        <dt>{key} · {type}</dt><dd>{record(node.metadata.args) ? show(node.metadata.args[key]) : ''}</dd>
      </div>)}
      {Object.keys(d.outputs ?? {}).length > 0 && <><dt>Результат</dt><dd>{Object.keys(d.outputs!).join(', ')}</dd></>}
      <dt>Переходы</dt><dd>{d.ports.join(', ')}</dd>
    </dl>
  </section>
}

export function ComponentExplorer({ selected, children }: { selected?: Node | null; children: ReactNode }) {
  const [path, setPath] = useState<string[]>([])
  const levels = useMemo(() => {
    const result: Node[] = []
    let current = selected
    for (const id of path) {
      const d = definition(current)
      if (!current || !d || current.id !== id) break
      result.push(current)
      current = internalNodes(current, d).find(n => n.id === path[result.length])
    }
    return result
  }, [selected, path])
  return <div className="space-y-3">
    {levels.length > 0 && <nav aria-label="Путь в графе" className="flex flex-wrap items-center gap-2 text-xs">
      <button type="button" className="underline" onClick={() => setPath([])}>Воркфлоу</button>
      {levels.map((level, i) => <span key={i}> / <button type="button" aria-current={i === levels.length - 1 ? 'page' : undefined}
        onClick={() => setPath(path.slice(0, i + 1))}>{level.id}</button></span>)}
    </nav>}
    {selected?.type === 'preset' && !levels.length && <section className="rounded-lg border border-border p-3 text-sm">
      <h4 className="font-medium">Пресет {String(selected.metadata.presetType)} · v{String(selected.metadata.version)}</h4>
      {['settings','args','on'].map((key, i) => record(selected.metadata[key]) &&
        <JsonViewer key={key} title={['Настройки','Аргументы','Выходы'][i]} data={selected.metadata[key]} />)}
    </section>}
    <div hidden={levels.length > 0} className="space-y-3">
      {children}
      {selected && definition(selected) && <Interface node={selected} onOpen={() => setPath([selected.id])} />}
    </div>
    {levels.map((node, i) => <div key={JSON.stringify(path.slice(0, i + 1))} hidden={i !== levels.length - 1}>
      <Level node={node} open={id => setPath([...path.slice(0, i + 1), id])} />
    </div>)}
  </div>
}
