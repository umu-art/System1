import type { HttpCredentialReference, WorkflowApi } from 's1-ui-api'
import { validateApiKey, type KeyIssues } from '../../settings/apiKeyValidation.ts'

type Api = Pick<WorkflowApi, 'listHttpCredentials' | 'saveHttpCredentials'>
type Result = { ok: true; name: string } | { ok: false; issues: KeyIssues }

export function credentialNames(references: HttpCredentialReference[], origin: string) {
  return references
    .filter((key) => key.origin === origin)
    .map((key) => key.name)
    .sort()
}

export function listCredentials(api: Api, serviceId: string, signal: AbortSignal) {
  return api.listHttpCredentials({ serviceId }, { signal, cache: 'no-store', redirect: 'error' })
}

// The API can replace existing keys. Check a fresh list, including changes since the picker opened.
// Only the name may leave this function. Do not use a mutation cache for the form or the value.
export async function createCredential(
  api: Api,
  serviceId: string,
  origin: string,
  form: FormData,
  signal: AbortSignal,
): Promise<Result> {
  const secret = String(form.get('secret') ?? '')
  const checked = validateApiKey(origin, String(form.get('name') ?? ''), secret)
  if (Object.keys(checked.issues).length) return { ok: false, issues: checked.issues }
  const name = checked.name
  const current = await listCredentials(api, serviceId, signal)
  signal.throwIfAborted()
  if (credentialNames(current, checked.origin).includes(name))
    return { ok: false, issues: { name: 'duplicate' } }

  await api.saveHttpCredentials(
    { serviceId, httpCredentialSettings: { origin: checked.origin, values: { [name]: secret } } },
    { signal, cache: 'no-store', redirect: 'error' },
  )
  return { ok: true, name }
}
