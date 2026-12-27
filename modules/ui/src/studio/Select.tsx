import {
  Children,
  Fragment,
  isValidElement,
  useCallback,
  useId,
  useState,
  type ComponentPropsWithoutRef,
  type ReactNode,
} from 'react'
import { Check, ChevronDown } from 'lucide-react'
import { Select as Menu } from 'radix-ui'
import s from './Select.module.css'

type RenderChoice = (value: string, label: string) => ReactNode
type Selection = { value: string }
type Props = Omit<
  ComponentPropsWithoutRef<'button'>,
  'type' | 'value' | 'defaultValue' | 'onChange'
> & {
  value: string | number
  required?: boolean
  placeholder?: string
  onChange?: (event: { target: Selection; currentTarget: Selection }) => void
  onValueChange?: (value: string) => void
  renderOption?: RenderChoice
  renderValue?: RenderChoice
}

type Choice = {
  value: string
  label: string
  disabled?: boolean
  lang?: string
}

type Section = { label?: string; choices: Choice[] }

// Preserve the text from adjacent JSX expressions for keyboard search and the
// accessible name, even when the visible row contains a custom icon or preview.
function textOf(children: ReactNode): string {
  return Children.toArray(children)
    .map((node) =>
      isValidElement<{ children?: ReactNode }>(node) ? textOf(node.props.children) : String(node),
    )
    .join('')
}

function readOptions(children: ReactNode) {
  const sections: Section[] = []
  function collect(nodes: ReactNode, group?: ComponentPropsWithoutRef<'optgroup'>) {
    Children.forEach(nodes, (node) => {
      if (!isValidElement<ComponentPropsWithoutRef<'option'>>(node) || node.props.hidden) return
      const { children, disabled, label, value, lang } = node.props
      if (node.type === Fragment) collect(children, group)
      if (node.type === 'optgroup') collect(children, { label, disabled })
      if (node.type !== 'option') return

      let section = sections.at(-1)
      if (!section || section.label !== group?.label) {
        section = { label: group?.label, choices: [] }
        sections.push(section)
      }
      const text = textOf(children)
      section.choices.push({
        value: String(value ?? text),
        label: label ?? (text || String(value ?? '')),
        disabled: disabled || group?.disabled,
        lang,
      })
    })
  }
  collect(children)
  return sections
}

export function useDialogContainer() {
  const [dialog, setDialog] = useState<HTMLDialogElement | null>(null)
  // A native modal makes everything outside it inert, including body portals.
  const findDialog = useCallback((button: HTMLButtonElement | null) => {
    if (button) setDialog(button.closest('dialog'))
  }, [])
  return { dialog, findDialog }
}

// A controlled, single-value picker. Radix owns keyboard navigation, focus
// restoration, form submission and collision handling, including empty values.
export function Select({
  children,
  value,
  required,
  name,
  form,
  disabled,
  onValueChange,
  onChange,
  renderOption,
  renderValue = renderOption,
  placeholder = '—',
  className,
  ...trigger
}: Props) {
  const fallbackId = useId()
  const id = trigger.id ?? fallbackId
  const { dialog, findDialog } = useDialogContainer()
  const sections = readOptions(children)
  const current = String(value)
  const selected = sections
    .flatMap((section) => section.choices)
    .find((option) => option.value === current)

  function item(choice: Choice) {
    return (
      <Menu.Item
        key={choice.value}
        className={s.item}
        value={choice.value}
        textValue={choice.label}
        disabled={choice.disabled}
        lang={choice.lang}
      >
        <Menu.ItemText>{renderOption?.(choice.value, choice.label) ?? choice.label}</Menu.ItemText>
        <Menu.ItemIndicator className={s.check}>
          <Check size={16} />
        </Menu.ItemIndicator>
      </Menu.Item>
    )
  }

  return (
    <Menu.Root
      value={current}
      name={name}
      form={form}
      required={required}
      disabled={disabled || !sections.length}
      onValueChange={(value) => {
        onValueChange?.(value)
        const target = { value }
        onChange?.({ target, currentTarget: target })
      }}
    >
      <Menu.Trigger
        {...trigger}
        id={id}
        ref={findDialog}
        data-studio-select=""
        className={[s.trigger, className].filter(Boolean).join(' ')}
      >
        <span className={s.value} lang={selected?.lang}>
          {selected
            ? (renderValue?.(selected.value, selected.label) ?? selected.label)
            : placeholder}
        </span>
        <Menu.Icon className={s.arrow}>
          <ChevronDown size={15} />
        </Menu.Icon>
      </Menu.Trigger>
      <Menu.Portal container={dialog}>
        <Menu.Content
          position="popper"
          align="start"
          sideOffset={5}
          collisionPadding={10}
          className={s.surface + ' ' + s.popup}
          aria-labelledby={trigger['aria-labelledby'] ?? id}
          onEscapeKeyDown={(event) => event.stopPropagation()}
          onKeyDown={(event) => event.stopPropagation()}
        >
          <Menu.Viewport className={s.viewport}>
            {sections.map((section, index) =>
              section.label === undefined ? (
                section.choices.map(item)
              ) : (
                <Menu.Group key={index}>
                  <Menu.Label className={s.label}>{section.label}</Menu.Label>
                  {section.choices.map(item)}
                </Menu.Group>
              ),
            )}
          </Menu.Viewport>
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  )
}
