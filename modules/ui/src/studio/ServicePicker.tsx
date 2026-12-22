import { useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Dialog, Popover } from 'radix-ui'
import { type ServiceDto, ResponseError } from 's1-ui-api'
import { servicesApi } from './api'
import { initials } from './Avatar'
import { Icon } from './Icon'
import { useLocale } from './locale'
import s from './Studio.module.css'

function ServiceIcon({ name }: { name: string }) {
  return (
    <span className={s.mark} aria-hidden>
      {initials(name)}
    </span>
  )
}

type Props = {
  createOnly?: boolean
  active?: ServiceDto
  services: ServiceDto[]
  select: (service: ServiceDto) => void
  ownerId: string
}

export function ServicePicker({ active, services, select, ownerId, createOnly }: Props) {
  const [search, setSearch] = useState('')
  const [open, setOpen] = useState(false)
  const nameField = useRef<HTMLInputElement>(null)
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const { t } = useLocale()
  const client = useQueryClient()
  const create = useMutation({
    mutationFn: () =>
      servicesApi.createService({ createServiceRequest: { ownerId, name: name.trim() } }),
    onSuccess(service) {
      client.setQueryData<ServiceDto[]>(['studio', 'services', ownerId], (previous) => [
        service,
        ...(previous ?? []).filter((item) => item.id !== service.id),
      ])
      void client.invalidateQueries({ queryKey: ['services'] })
      setName('')
      setCreating(false)
      select(service)
    },
  })
  const visible = services.filter((service) =>
    service.name.toLowerCase().includes(search.trim().toLowerCase()),
  )
  const title = t('Создать сервис', 'Create service')
  return (
    <>
      {createOnly ? (
        <button
          className={s.primary}
          onClick={() => {
            create.reset()
            setCreating(true)
          }}
        >
          <Icon name="plus" size={16} />
          {title}
        </button>
      ) : (
        <Popover.Root
          open={open}
          onOpenChange={(next) => {
            setOpen(next)
            setSearch('')
          }}
        >
          <Popover.Trigger
            className={s.picker}
            title={active?.name}
            aria-label={t('Выбор сервиса', 'Select service')}
          >
            {active ? <ServiceIcon name={active.name} /> : <Icon name="plus" size={18} />}
            <span className={s.cut}>{active?.name ?? t('Сервисы', 'Services')}</span>
            <Icon name="down" size={14} />
          </Popover.Trigger>
          <Popover.Content sideOffset={6} align="start" collisionPadding={10} className={s.popup}>
            <p>{t('Сервисы', 'Services')}</p>
            {services.length > 5 && (
              <label className={s.find}>
                <Icon name="search" size={16} />
                <input
                  autoComplete="off"
                  placeholder={t('Найти сервис', 'Find a service')}
                  value={search}
                  onChange={(event) => setSearch(event.currentTarget.value)}
                />
              </label>
            )}
            <div className={s.options}>
              {visible.map((service) => (
                <button
                  key={service.id}
                  type="button"
                  onClick={() => {
                    select(service)
                    setOpen(false)
                    setSearch('')
                  }}
                >
                  <ServiceIcon name={service.name} />
                  <span>{service.name}</span>
                  {service.id === active?.id && <Icon name="check" size={16} />}
                </button>
              ))}
              {!!search && !visible.length && <p>{t('Ничего не найдено', 'No results')}</p>}
            </div>
            <hr />
            <button
              type="button"
              onClick={() => {
                setOpen(false)
                create.reset()
                setCreating(true)
              }}
            >
              <Icon name="plus" size={17} />
              {title}
            </button>
          </Popover.Content>
        </Popover.Root>
      )}
      <Dialog.Root
        open={creating}
        onOpenChange={(value) => !create.isPending && setCreating(value)}
      >
        <Dialog.Overlay className={s.overlay} />
        <Dialog.Content
          className={s.modal}
          aria-describedby={undefined}
          onOpenAutoFocus={(event) => {
            event.preventDefault()
            nameField.current?.focus()
          }}
        >
          <Dialog.Title>{t('Новый сервис', 'New service')}</Dialog.Title>
          <Dialog.Close disabled={create.isPending} aria-label={t('Закрыть', 'Close')}>
            <Icon name="x" size={18} />
          </Dialog.Close>
          <form
            onSubmit={(event) => {
              event.preventDefault()
              if (name.trim() && !create.isPending) create.mutate()
            }}
          >
            <label>
              {t('Название сервиса', 'Service name')}
              <input
                autoComplete="off"
                ref={nameField}
                value={name}
                maxLength={1024}
                required
                disabled={create.isPending}
                onChange={(event) => {
                  setName(event.currentTarget.value)
                  create.reset()
                }}
              />
            </label>
            {create.isError && (
              <p role="alert">
                {create.error instanceof ResponseError && create.error.response.status < 500
                  ? t(
                      'Не удалось создать сервис. Проверьте название и права доступа.',
                      'Could not create the service. Check the name and your access.',
                    )
                  : t(
                      'Не удалось получить подтверждение. Проверьте список сервисов перед повтором.',
                      'No confirmation received. Check your services before retrying.',
                    )}
              </p>
            )}
            <div className={s.footer}>
              <Dialog.Close disabled={create.isPending}>{t('Отмена', 'Cancel')}</Dialog.Close>
              <button className={s.primary} disabled={!name.trim() || create.isPending}>
                {create.isPending ? t('Создаём…', 'Creating…') : t('Создать', 'Create')}
              </button>
            </div>
          </form>
        </Dialog.Content>
      </Dialog.Root>
    </>
  )
}
