import { useId, useState } from 'react'
import { useLocale } from '../locale'
import { DestinationPicker, type DestinationItem } from './DestinationPicker'
import { useScenarioCommands } from './ScenarioCommandsContext'
import css from './Editor.module.css'

// The backend stores the command itself, not a workflow ID. Keep unknown
// commands editable and resolve a name only for an unambiguous live entry.
export function useScenarioItems() {
  const { t } = useLocale()
  const prefix = useId()
  return useScenarioCommands().map(({ command, name }) => ({
    id: prefix + command,
    command,
    icon: 'scenario' as const,
    label: name,
    detail:
      name === command ? t('Сценарий', 'Workflow') : t('Сценарий · ', 'Workflow · ') + command,
  }))
}

export function ButtonCommand({
  value,
  onChange,
}: {
  value: string
  onChange: (command: string) => void
}) {
  const { t } = useLocale()
  const scenarios = useScenarioItems()
  const [manual, setManual] = useState(false)
  const selected = !manual && scenarios.find((item) => item.command === value)
  const other: DestinationItem = {
    id: '',
    icon: 'command',
    label: t('Своя команда', 'Custom command'),
  }
  const label = t('Действие кнопки', 'Button action')
  const pending = !manual && value === '/' && !!scenarios.length
  const prompt = {
    id: 'pick',
    label: t('Выберите сценарий или команду', 'Choose a workflow or command'),
    disabled: true,
  }
  return (
    <>
      {!!scenarios.length && (
        <div className={css.field}>
          <span>{label}</span>
          <DestinationPicker
            label={label}
            value={pending ? prompt.id : selected ? selected.id : ''}
            items={pending ? [prompt, ...scenarios, other] : [...scenarios, other]}
            onChange={(id) => {
              const next = scenarios.find((item) => item.id === id)
              setManual(!next)
              if (next) onChange(next.command)
            }}
          />
        </div>
      )}
      {!pending && !selected && (
        <label className={css.field}>
          {t('Команда', 'Command')}
          <input
            value={value}
            maxLength={33}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setManual(true)
              onChange(e.target.value)
            }}
          />
        </label>
      )}
    </>
  )
}
