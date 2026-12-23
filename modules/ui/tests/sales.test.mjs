import assert from 'node:assert/strict'
import test from 'node:test'
import {
  isTrialPayment,
  shopSettings,
  validReturnUrl,
  testInvoiceForRun,
} from '../src/lib/sales.ts'
import { paymentEntries, readGraph } from '../src/studio/scenarios/workflow.ts'

test('test shop is explicit, an omitted return URL lets the service choose the return channel', () => {
  const values = (url, test) => JSON.parse(JSON.stringify(shopSettings(' 123 ', 'key', url, test)))
  assert.deepEqual(values('  ', true), { shopId: '123', secretKey: 'key', test: true })
  assert.deepEqual(values(' https://example.invalid/ok ', false), {
    shopId: '123',
    secretKey: 'key',
    returnUrl: 'https://example.invalid/ok',
  })
  for (const url of ['', '   ', 'https://example.invalid/return']) assert.ok(validReturnUrl(url))
  for (const url of [
    'http://example.invalid',
    'https://user@example.invalid',
    '/home',
    'https://',
    'https:///bad',
    'https:// example.invalid',
  ]) {
    assert.equal(validReturnUrl(url), false)
  }
})

test('a trial checkout belongs to the selected store service and never to a workflow', () => {
  const trial = {
    id: 'trial',
    test: true,
    serviceId: 's',
    paymentUrl: 'https://example.invalid/pay',
  }
  assert.ok(isTrialPayment(trial, 's'))
  assert.ok(isTrialPayment({ ...trial, paymentUrl: undefined }, 's', 'trial'))
  for (const change of [
    { id: 'other' },
    { test: false },
    { serviceId: 'other' },
    { runId: 'r' },
    { paymentUrl: 'http://example.invalid/pay' },
  ])
    assert.equal(isTrialPayment({ ...trial, ...change }, 's', 'trial'), false)
})

test('only a pending test invoice for this service, run and payment can open checkout', () => {
  const invoice = {
    id: 'p',
    test: true,
    serviceId: 's',
    runId: 'r',
    status: 'pending',
    paymentUrl: 'https://example.invalid/pay',
  }
  assert.equal(testInvoiceForRun(invoice, 's', 'r', 'p'), invoice)
  for (const change of [
    { id: 'other' },
    { test: false },
    { test: undefined },
    { serviceId: 'other' },
    { runId: 'other' },
    { runId: undefined },
    { status: 'canceled' },
    { status: 'succeeded' },
    { paymentUrl: ' ' },
    { paymentUrl: 'http://example.invalid' },
  ])
    assert.equal(testInvoiceForRun({ ...invoice, ...change }, 's', 'r', 'p'), undefined)
})

test('Studio offers only declared entries that can reach an invoice, including through cycles', () => {
  const block = (id, type, metadata) => ({ id, type, metadata: JSON.stringify(metadata) })
  const graph = readGraph(
    [
      block('start', 'command', { scope: 'entry', command: '/buy', next: 'reply' }),
      block('reply', 'wait_message', { next: 'pick' }),
      block('pick', 'condition', { cases: [{ next: 'reply' }], default: 'pay' }),
      block('pay', 'create_invoice', { amount: { value: '125.00', currency: 'RUB' } }),
      block('unrelated', 'wait_message', { scope: 'entry', next: 'unrelated' }),
      block('missing', 'wait_message', { scope: 'entry', next: 'broken' }),
    ],
    'ru',
  )
  assert.deepEqual(paymentEntries('workflow', graph), [
    { workflowId: 'workflow', entryBlockId: 'start', title: '/buy' },
  ])
  assert.deepEqual(paymentEntries('workflow', null), [])
})
