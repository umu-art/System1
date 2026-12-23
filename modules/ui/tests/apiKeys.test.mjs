import assert from 'node:assert/strict'
import test from 'node:test'
import {
  issueText,
  rejectedFields,
  validateApiKey,
  validateSecret,
} from '../src/studio/settings/apiKeyValidation.ts'

const address = 'https://api.example.com'
const name = 'my_key-1'
const value = 'a single line'

test('API key validation reports each missing field together', () => {
  assert.deepEqual(validateApiKey('', '', '').issues, {
    origin: 'addressRequired',
    name: 'nameRequired',
    secret: 'secretRequired',
  })
  assert.deepEqual(validateApiKey('http://api.example.com', 'Bad', ' leading').issues, {
    origin: 'https',
    name: 'firstLetter',
    secret: 'spaces',
  })
})

test('API origins normalize the host and default HTTPS port for duplicate detection', () => {
  assert.deepEqual(validateApiKey(' HTTPS://Api.Example.COM:443 ', name, value), {
    origin: address,
    name,
    issues: {},
  })
  assert.equal(validateApiKey(address + ':8443', name, value).origin, address + ':8443')
  assert.equal(validateApiKey('https://[::1]:8443', name, value).origin, 'https://[::1]:8443')
})

test('unexpected parts of an API address are rejected, never silently discarded', () => {
  for (const [url, issue] of [
    ['not a URL', 'https'],
    ['https://', 'address'],
    [address + ':', 'address'],
    [address + ':99999', 'address'],
    [address + '/', 'path'],
    [address + '/v1', 'path'],
    [address + '?token=private', 'path'],
    [address + '#fragment', 'path'],
    ['https://u:p@api.example.com', 'credentials'],
    ['https://api.example.com\\path', 'address'],
    ['https://' + 'a'.repeat(1017), 'addressLength'],
  ]) {
    const result = validateApiKey(url, name, value)
    assert.deepEqual(result.issues, { origin: issue })
    assert.equal(result.origin, '')
  }
})

test('API key names are limited to 64 characters with a lowercase initial letter', () => {
  for (const [key, issue] of [
    ['1_key', 'firstLetter'],
    ['ключ', 'firstLetter'],
    ['first key', 'characters'],
    ['firstKey', 'characters'],
    ['a'.repeat(65), 'nameLength'],
  ]) {
    assert.deepEqual(validateApiKey(address, key, value).issues, { name: issue })
  }
  assert.deepEqual(validateApiKey(address, 'a'.repeat(64), value).issues, {})
})

test('key validation uses UTF-8 byte lengths and never returns the secret', () => {
  for (const [key, issue] of [
    ['  value', 'spaces'],
    ['value ', 'spaces'],
    ['value\u0085', 'spaces'],
    ['value\tvalue', 'controls'],
    ['value\x7f', 'controls'],
    ['я'.repeat(1025), 'secretLength'],
  ]) {
    assert.deepEqual(validateApiKey(address, name, key), {
      origin: address,
      name,
      issues: { secret: issue },
    })
  }
  assert.deepEqual(validateApiKey(address, name, 'я'.repeat(1024)), {
    origin: address,
    name,
    issues: {},
  })
})

test('replacement validates only the new value and leaves the stored reference alone', () => {
  assert.deepEqual(validateSecret(value), {})
  assert.deepEqual(validateSecret(''), { secret: 'secretRequired' })
  assert.deepEqual(validateSecret(' trailing '), { secret: 'spaces' })
})

test('only recognized server errors become field errors and never include response text', () => {
  const badAddress = { message: 'Требуется HTTPS-адрес API без пути или параметров' }
  const badPair = { message: 'Некорректное имя или значение ключа API' }
  assert.deepEqual(rejectedFields(badAddress, false), { origin: 'rejectedOrigin' })
  assert.equal(rejectedFields(badAddress, true), undefined)
  assert.deepEqual(rejectedFields(badPair, false), { secret: 'rejectedPair' })
  assert.deepEqual(rejectedFields(badPair, true), { secret: 'rejectedSecret' })
  for (const payload of [
    null,
    'private',
    {},
    { message: 'private' },
    { message: badPair.message + ': private' },
  ]) {
    assert.equal(rejectedFields(payload, false), undefined)
  }
  for (const [ru, en] of Object.values(issueText)) {
    assert.ok(ru && en && ru !== en)
  }
})
