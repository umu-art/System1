import { useEffect, useState } from 'react'
import { ArrowRight, Check, ChevronRight, Layers3, Play } from 'lucide-react'
import { Button } from '@/components/ui'
import { extractBlockTransitions } from './demo-workflows'

type Fields = Record<string, unknown>
type Block = { id: string; type: string; metadata: Fields }
type Scenario = { id: string; title: string; detail: string; blocks: Block[] }
type Definition = {
  name: string; version: number; title: string; description: string; blocks: Block[]
  settings?: Record<string, { title: string; default: unknown; block: string; field: string }>
}
type Catalog = { definitions: Definition[]; scenarios: Scenario[] }
type Run = {
  runId: string; status: string; blockId?: string; activePresetId?: string; waitingPaymentId?: string
  error?: string; prompt?: string; presetResults?: Record<string, Fields>; presetPorts?: Record<string, string>
}
type Form = Record<string, string>
type Session = { scenarioId: string; runId?: string; form: Form }
const sessionKey = 'system1.preset-preview.v1'
const serviceId = '00000000-0000-0000-0000-000000000101'
const inputClass = 'w-full rounded-md border border-border bg-background px-3 py-2 text-sm text-foreground'
const runLabels: Record<string, string> = {
  waiting_message: 'Ждёт ответа', waiting_payment: 'Ждёт оплаты', completed: 'Завершён', failed: 'Ошибка',
}

function restore(): Session {
  try {
    const stored = JSON.parse(sessionStorage.getItem(sessionKey) || 'null')
    if (stored && typeof stored.scenarioId === 'string') return { ...stored, form: stored.form || {} }
  } catch { /* A new tab starts with a clean workbench. */ }
  return { scenarioId: 'video', form: {} }
}
async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const response = await fetch(path, {
    method, headers: { 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body),
  })
  const data = await response.json()
  if (!response.ok) throw new Error(data.message || data.error || response.statusText)
  return data
}
function display(value: unknown) { return typeof value === 'string' ? value : JSON.stringify(value) }
function fields(block: Block, d: Definition) {
  const settings = (block.metadata.settings ?? {}) as Fields
  const args = (block.metadata.args ?? {}) as Fields
  return [
    ...Object.entries(d.settings ?? {}).map(([name, spec]) => ({
      key: name, group: 'settings', label: spec.title, value: settings[name] ?? spec.default,
    })),
    ...Object.entries(args).map(([key, value]) => ({ key, group: 'args', label: key, value })),
  ]
}
function definition(block: Block, catalog: Catalog) {
  return catalog.definitions.find(d => d.name === block.metadata.presetType && d.version === block.metadata.version)
}

function InternalSteps({ nodes, owner, catalog, run }: {
  nodes: Block[]; owner: string; catalog: Catalog; run?: Run
}) {
  return <ul className="mt-2 divide-y divide-border">{nodes.map(n => {
    const path = owner + '/' + n.id
    const active = run?.blockId === path
    const nested = definition(n, catalog) ?? n.metadata.definition as Definition | undefined
    return <li key={n.id} aria-current={active ? 'step' : undefined} className="py-2">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <code className={active ? 'font-semibold' : ''}>{active ? path : n.id}</code>
        <span className="text-secondary">{n.type}{active && ' · ' + (runLabels[run.status] ?? run.status)}</span>
      </div>
      {nested?.blocks && <details className="mt-1 pl-2"><summary className="cursor-pointer">{nested.title}</summary>
        <InternalSteps nodes={nested.blocks} owner={path} catalog={catalog} run={run} /></details>}
      {extractBlockTransitions(n.metadata).map((edge, i) => <div key={i} className="mt-1 flex items-center gap-1 text-xs text-secondary">
        <span>{edge.label}</span><ArrowRight size={11}/><code>{edge.targetId}</code></div>)}
    </li>
  })}</ul>
}

export default function PresetPreview() {
  const [catalog, setCatalog] = useState<Catalog>()
  const [session, setSession] = useState<Session>(restore)
  const [run, setRun] = useState<Run>()
  const [selected, select] = useState('')
  const [answer, setAnswer] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)
  const scenario = catalog?.scenarios.find(s => s.id === session.scenarioId)
  useEffect(() => {
    let current = true
    request<Catalog>('/preview/examples').then(value => { if (current) setCatalog(value) })
      .catch(e => { if (current) setError(String(e)) })
    return () => { current = false }
  }, [reload])
  useEffect(() => { sessionStorage.setItem(sessionKey, JSON.stringify(session)) }, [session])
  useEffect(() => {
    if (!session.runId || run?.runId === session.runId) return
    let current = true
    request<Run>('/api/workflow-engine/run/' + session.runId)
      .then(value => { if (current) { setRun(value); if (value.activePresetId) select(value.activePresetId) } }).catch(e => { if (current) setError(String(e)) })
    return () => { current = false }
  }, [session.runId, run?.runId, reload])

  const presets = scenario?.blocks.filter(b => b.type === 'preset') ?? []
  const block = presets.find(b => b.id === selected) ?? presets[0]
  const d = catalog && block && definition(block, catalog)
  const activeBlock = presets.find(b => b.id === run?.activePresetId)
  const activeTitle = activeBlock && catalog && definition(activeBlock, catalog)?.title
  const locked = busy || Boolean(session.runId)
  function changeScenario(id: string) {
    setSession({ scenarioId: id, form: {} }); setRun(undefined); select(''); setError(''); setAnswer('')
  }
  function openPreset(index: string) {
    if (!catalog || index === '') return
    const target = catalog.definitions[Number(index)]
    const matches = (b: Block) => definition(b, catalog) === target
    const example = scenario?.blocks.some(matches) ? scenario : catalog.scenarios.find(s => s.blocks.some(matches))
    const instance = example?.blocks.find(matches)
    if (!example || !instance) return
    if (example.id !== scenario?.id) changeScenario(example.id)
    select(instance.id)
  }
  async function perform(action: () => Promise<void>) {
    setBusy(true); setError('')
    try { await action() } catch (e) { setError(e instanceof Error ? e.message : String(e)) }
    finally { setBusy(false) }
  }
  async function start() {
    if (!scenario || !catalog) return
    const workflowId = crypto.randomUUID(), runId = crypto.randomUUID()
    const blocks = structuredClone(scenario.blocks)
    blocks[0].metadata.command = '/preview_' + workflowId.replaceAll('-', '').slice(0, 24)
    for (const b of blocks) {
      const spec = definition(b, catalog)
      if (!spec) continue
      for (const f of fields(b, spec)) {
        const value = session.form[[b.id, f.group, f.key].join('.')]
        if (value === undefined) continue
        const group = (b.metadata[f.group] ??= {}) as Fields
        try { group[f.key] = typeof f.value === 'string' ? value : JSON.parse(value) }
        catch { throw new Error('Проверьте значение поля «' + f.label + '»') }
      }
    }
    await request('/api/workflow-validator/workflow/' + workflowId + '/graph', 'PUT', {
      serviceId, blocks: blocks.map(b => ({ ...b, metadata: JSON.stringify(b.metadata) })),
    })
    const next = await request<Run>('/api/workflow-engine/run', 'POST', { runId, workflowId, entryBlockId: 'start' })
    setRun(next); setSession(s => ({ ...s, runId })); select(next.activePresetId ?? block?.id)
  }
  async function send(event: Fields) {
    if (!run) return
    const next = await request<Run>('/api/workflow-engine/run/' + run.runId + '/events', 'POST', {
      eventId: crypto.randomUUID(), ...event,
    })
    setRun(next); setAnswer(''); if (next.activePresetId) select(next.activePresetId)
  }
  return <main className="min-h-screen bg-background text-foreground">
    <header className="border-b border-border px-5 py-4 sm:px-9">
      <div className="mx-auto flex max-w-7xl items-center gap-3">
        <span className="font-semibold">System1</span><span className="text-muted">/</span>
        <span className="text-sm text-secondary">Локальный стенд workflow</span>
      </div>
    </header>
    <div className="mx-auto max-w-7xl px-5 py-7 sm:px-9">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Пресеты сценариев</h1>
        {catalog && <label className="grid gap-1 text-xs text-secondary">Каталог пресетов
          <select className={inputClass} value="" disabled={busy} onChange={e => openPreset(e.target.value)}>
            <option value="">Открыть пример блока…</option>
            {catalog.definitions.map((spec, i) => <option key={spec.name + '@' + spec.version} value={i}>{spec.title} · v{spec.version}</option>)}
          </select></label>}
      </div>
      <nav aria-label="Сценарии" className="mt-5 flex flex-wrap gap-2">
        {catalog?.scenarios.map(s => <Button key={s.id} size="sm" disabled={busy} aria-pressed={s.id === scenario?.id}
          variant={s.id === scenario?.id ? 'primary' : 'outline'} onClick={() => { if (s.id !== scenario?.id) changeScenario(s.id) }}>{s.title}</Button>)}
      </nav>
      {error && <div role="alert" className="my-4 rounded-md border border-border p-3 text-sm">
        {error} <button className="underline" onClick={() => { setError(''); setReload(n => n + 1) }}>Обновить</button>
      </div>}
      {!catalog && !error && <p className="mt-6 text-sm">Загрузка сценариев…</p>}
      {scenario && <div className="mt-6 grid gap-6 lg:grid-cols-[minmax(0,3fr)_minmax(290px,2fr)]">
        <section className="min-w-0 rounded-xl border border-border bg-surface p-4 sm:p-6">
          <h2 className="text-xl font-semibold">{scenario.title}</h2>
          <p className="mt-1 text-sm text-secondary">{scenario.detail}</p>
          <div className="my-5 divide-y divide-border border-y border-border">
            {presets.map(b => {
              const spec = definition(b, catalog!)
              return <button type="button" key={b.id} aria-pressed={block?.id === b.id} onClick={() => select(b.id)}
                className={'flex w-full items-center gap-3 px-2 py-3 text-left hover:bg-elevated ' + (block?.id === b.id ? 'bg-elevated' : '')}>
                {run?.presetPorts?.[b.id] ? <Check size={17} aria-label="Завершён" /> : <Layers3 size={17} />}
                <span className="min-w-0 flex-1 text-sm font-medium">{spec?.title ?? b.id}</span>
                <span className="text-xs text-secondary">{run?.activePresetId === b.id ? runLabels[run.status] : run?.presetPorts?.[b.id]}</span>
                <ChevronRight size={15} />
              </button>
            })}
          </div>
          {block && d && <div className="space-y-4">
            <div><h3 className="font-medium">{d.title}</h3><code className="text-xs text-secondary">{d.name} · v{d.version}</code></div>
            <p className="text-sm text-secondary">{d.description}</p>
            {fields(block, d).map(f => {
              const key = [block.id, f.group, f.key].join('.')
              return <label key={key} className="block space-y-1 text-sm"><span>{f.label}</span>
                <input className={inputClass} readOnly={locked} value={session.form[key] ?? display(f.value)}
                  onChange={e => setSession({ ...session, form: { ...session.form, [key]: e.target.value } })} /></label>
            })}
            <details key={block.id} className="border-t border-border pt-3 text-sm">
              <summary className="cursor-pointer font-medium">Внутренние шаги и выходы</summary>
              <InternalSteps nodes={d.blocks} owner={block.id} catalog={catalog!} run={run} />
              {Object.entries((block.metadata.on ?? {}) as Fields).map(([port, target]) => <p key={port} className="flex items-center gap-2 py-1 text-xs">
                {port}<ArrowRight size={12}/>{String(target)}</p>)}
            </details>
          </div>}
        </section>
        <section className="h-fit min-w-0 rounded-xl border border-border bg-surface p-4 sm:p-6" aria-label="Исполнение">
          <div className="flex items-center justify-between gap-2"><h2 className="text-lg font-semibold">Запуск</h2>
            {run && <span role="status" className="text-sm font-medium">{runLabels[run.status] ?? run.status}</span>}
          </div>
          {!session.runId ? <div className="mt-4">
            <p className="mb-4 text-sm text-secondary">Измените настройки и пройдите сценарий с тестовыми данными.</p>
            <Button disabled={busy} onClick={() => void perform(start)}><Play size={15}/>Запустить сценарий</Button>
          </div> : <>
            {activeTitle && <p className="mt-3 text-sm font-medium">{activeTitle}</p>}
            {run?.blockId && !activeBlock && <code className="mt-3 block break-all text-xs text-secondary">{run.blockId}</code>}
            {run?.prompt && <p className="my-4 rounded-md bg-elevated p-3 text-sm">{run.prompt}</p>}
            {run?.status === 'waiting_message' && <form className="space-y-2" onSubmit={e => { e.preventDefault(); if (answer.trim()) void perform(() => send({text: answer})) }}>
              <label className="block text-sm">Ответ<input className={inputClass + ' mt-1'} value={answer} onChange={e => setAnswer(e.target.value)}/></label>
              <Button disabled={busy || !answer.trim()} type="submit">Отправить</Button>
            </form>}
            {run?.status === 'waiting_payment' && <div className="flex flex-wrap gap-2">{['succeeded','canceled'].map((status,i) =>
              <Button key={status} disabled={busy} variant={i ? 'outline' : 'primary'} onClick={() => void perform(() => send({paymentId:run.waitingPaymentId,paymentStatus:status}))}>
                {i ? 'Отменить платёж' : 'Подтвердить оплату'}</Button>)}</div>}
            {run?.error && <p role="alert" className="mt-3 text-sm">{run.error}</p>}
            {run?.presetResults && <div className="mt-5"><h3 className="text-sm font-medium">Сохранённые результаты</h3>
              {presets.filter(b => run.presetResults?.[b.id]).map(b => <div key={b.id} className="mt-2 border-t border-border pt-2">
                <div className="flex justify-between gap-2 text-sm"><span>{definition(b,catalog!)?.title}</span><code>{run.presetPorts?.[b.id]}</code></div>
                {Object.entries(run.presetResults![b.id]).map(([key,value]) => <p key={key} className="break-words py-1 text-xs text-secondary">{key} · {display(value)}</p>)}
              </div>)}</div>}
            <button type="button" disabled={busy} className="mt-5 text-sm underline" onClick={() => {
              setSession(s => ({ ...s, runId: undefined })); setRun(undefined); setAnswer(''); setError('')
            }}>К настройкам нового запуска</button>
          </>}
        </section>
      </div>}
    </div>
  </main>
}
