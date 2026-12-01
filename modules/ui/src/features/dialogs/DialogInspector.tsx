import { useState } from 'react'
import type { DialogDto, ServiceClientDto } from 's1-ui-api'
import { Badge, CopyChip, JsonViewer, SegmentedTabs } from '@/components/ui'
import { formatDateTime } from '@/lib/utils'

export function DialogInspector({
  dialog,
  messagesCount,
  clientMap,
}: {
  dialog: DialogDto
  messagesCount: number
  clientMap: Map<string, ServiceClientDto>
}) {
  const [tab, setTab] = useState<'details' | 'json'>('details')

  return (
    <aside className="hidden w-80 shrink-0 flex-col border-l border-border bg-sidebar xl:flex">
      <div className="flex items-center justify-between border-b border-border px-4 py-2.5">
        <SegmentedTabs
          layoutId="dialog-inspector-tab"
          value={tab}
          onChange={setTab}
          options={[
            { value: 'details', label: 'Контекст' },
            { value: 'json', label: 'JSON' },
          ]}
        />
      </div>

      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
        {tab === 'details' ? (
          <>
            <div className="space-y-2">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Параметры диалога
              </div>
              <div className="space-y-2.5 rounded-xl border border-border bg-surface p-3.5 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">Dialog ID</span>
                  <CopyChip value={dialog.id} />
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">Тип</span>
                  <span className="font-mono text-foreground">{dialog.type}</span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">Сообщений</span>
                  <span className="font-mono text-foreground tabular-nums">{messagesCount}</span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">Последнее</span>
                  <span className="font-mono text-[11px] text-secondary tabular-nums">
                    {formatDateTime(dialog.lastMessageAt ?? dialog.created)}
                  </span>
                </div>
              </div>
            </div>

            <div className="space-y-2">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Участники ({dialog.clientIds.length})
              </div>
              {dialog.clientIds.map((cid) => {
                const c = clientMap.get(cid)
                return (
                  <div
                    key={cid}
                    className="space-y-2 rounded-xl border border-border bg-surface p-3.5 text-xs"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium text-foreground">
                        {c?.displayName || 'Клиент не в кэше'}
                      </span>
                      {c && (
                        <Badge variant={c.blocked ? 'danger' : 'analytics'}>
                          {c.blocked ? 'Заблокирован' : 'Активен'}
                        </Badge>
                      )}
                    </div>
                    {c?.phone && (
                      <div className="font-mono text-[11px] text-secondary tabular-nums">
                        {c.phone}
                      </div>
                    )}
                    {c?.email && <div className="font-mono text-[11px] text-muted">{c.email}</div>}
                    <CopyChip value={cid} full />
                  </div>
                )
              })}
            </div>
          </>
        ) : (
          <JsonViewer data={dialog} title="DialogDto" maxHeightClass="max-h-[75vh]" />
        )}
      </div>
    </aside>
  )
}
