import test from 'node:test'
import assert from 'node:assert/strict'
import { createBlock } from '../src/studio/scenarios/lifecycle.ts'
import { commandsForScenario, publishedCommands } from '../src/studio/scenarios/scenarioCommands.ts'

const button = createBlock('send_message', 'done', {
  text: 'Choose',
  buttons: [{ text: 'Details', command: '/details' }],
})
const command = (value, scope = 'entry', id = value) =>
  createBlock('command', id, { scope, command: value, next: button.id })
const workflow = (...entries) => [...entries, button]

test('a workflow can have several entry commands and a free-text trigger, but only commands can be linked', () => {
  const live = new Map([
    ['account', workflow(command('/profile'), command('/settings'))],
    [
      'info',
      workflow(
        createBlock('wait_message', 'inbox', { scope: 'entry', next: 'done' }),
        command('/info'),
        command('/confirm', 'run'),
      ),
    ],
  ])
  assert.deepEqual(publishedCommands(live, 'ru'), [
    { command: '/profile', name: '/profile · /settings', workflowId: 'account' },
    { command: '/settings', name: '/profile · /settings', workflowId: 'account' },
    { command: '/info', name: 'Входящее сообщение · /info', workflowId: 'info' },
  ])
  assert.equal(publishedCommands(live, 'en').at(-1).name, 'Incoming message · /info')
})

test('duplicate entries and command waits cannot be offered as unambiguous destinations', () => {
  const entries = [
    ['one', workflow(command('/queue'), command('/invoice'), command('/details'))],
    ['two', workflow(command('/queue', 'run'), command('/invoice'))],
  ]
  for (const rows of [entries, [...entries].reverse()]) {
    assert.deepEqual(publishedCommands(new Map(rows), 'ru'), [
      { command: '/details', name: '/queue · /invoice · /details', workflowId: 'one' },
    ])
  }
})

test('unavailable and malformed entries do not become command suggestions', () => {
  const invalid = new Map([
    ['broken-json', workflow({ ...command('/json'), metadata: '{' })],
    ['bad-name', workflow(command('/Bad Name'))],
    ['broken-next', [command('/missing')]],
    ['no-next', [createBlock('command', 'entry', { command: '/incomplete', scope: 'entry' })]],
    ['no-entry', workflow(command('/wait', 'run'))],
    ['bad-ids', workflow(command('/a', 'entry', 'dup'), command('/b', 'entry', 'dup'))],
  ])
  assert.deepEqual(publishedCommands(invalid, 'ru'), [])
})

test('each editor excludes itself and commands claimed by its own draft, without leaking drafts into other tabs', () => {
  const orders = workflow(command('/orders'))
  const status = workflow(command('/status'))
  const live = new Map([
    ['orders', orders],
    ['status', status],
  ])
  const catalog = publishedCommands(live, 'ru')
  const draft = workflow(command('/renamed'), command('/status', 'run'))
  assert.deepEqual(commandsForScenario(catalog, 'orders', draft), [])
  assert.deepEqual(commandsForScenario(catalog, 'orders', orders), [
    { command: '/status', name: '/status', workflowId: 'status' },
  ])
  assert.deepEqual(commandsForScenario(catalog, 'status', status), [
    { command: '/orders', name: '/orders', workflowId: 'orders' },
  ])
  live.set('orders', workflow(command('/renamed')))
  assert.deepEqual(commandsForScenario(publishedCommands(live, 'ru'), 'status', status), [
    { command: '/renamed', name: '/renamed', workflowId: 'orders' },
  ])
})
