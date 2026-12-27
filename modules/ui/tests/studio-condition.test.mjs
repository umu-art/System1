import assert from 'node:assert/strict'
import test from 'node:test'
import {
  asFormula,
  formulaText,
  writeFormula,
  readRules,
  writeRules,
  conditionProblem,
  blankRule,
} from '../src/studio/scenarios/cel/condition.ts'
import { inspectField } from '../src/studio/scenarios/cel/inspect.ts'

const variable = (rawReference, kind, path = rawReference) => ({ rawReference, kind, path })
const vars = [
  variable('input.city', 'string'),
  variable('event.text', 'string'),
  variable('dialog.balance', 'number'),
  variable('state.total', 'number'),
  variable('dialog.member', 'bool'),
  variable('file-1.result.files', 'list', 'steps["file-1"].result.files'),
  variable('state.in', 'number', 'state["in"]'),
]
const first = { ref: 'input.city', predicate: 'eq', value: 'London', next: 'go' }
const edit = (rows, join = '&&', original = first) => writeRules(original, { rows, join }, vars)
const wire = (branch) => JSON.parse(JSON.stringify(branch))

test('Simple edits keep the original scalar/length contract and branch target', () => {
  assert.deepEqual(readRules(first, vars).rows, [{ ref: 'input.city', op: 'eq', value: 'London' }])
  const length = edit([{ ref: 'input.city', op: 'length.gt', value: 3 }])
  assert.deepEqual(length, {
    ref: 'input.city',
    transform: 'length',
    predicate: 'gt',
    value: 3,
    next: 'go',
  })
  assert.deepEqual(edit([{ ref: 'dialog.member', op: 'eq', value: false }], '&&', length), {
    ref: 'dialog.member',
    predicate: 'eq',
    value: false,
    next: 'go',
  })
  assert.deepEqual(wire(edit([{ ref: 'file-1.result.files', op: 'length.gt', value: 0 }])), {
    expr: 'size(steps["file-1"].result.files) > 0',
    next: 'go',
  })
})

test('Rules can compare variables and allow an AND or OR branch without adding fields to the API', () => {
  const rows = [
    { ref: 'dialog.balance', op: 'ge', value: { ref: 'state.total' } },
    { ref: 'dialog.member', op: 'eq', value: true },
    { ref: 'state.in', op: 'ne', value: null },
  ]
  for (const join of ['&&', '||']) {
    const branch = wire(edit(rows, join))
    assert.deepEqual(branch, {
      expr: ['dialog.balance >= state.total', 'dialog.member == true', 'state["in"] != null'].join(
        ' ' + join + ' ',
      ),
      next: 'go',
    })
    assert.deepEqual(readRules(branch, vars), { rows, join })
    assert.equal(conditionProblem(branch, 'ru'), undefined)
  }
})

test('Quotes, format characters and logical operators in literals round-trip without injecting code', () => {
  const rows = ['contains', 'startsWith', 'endsWith', 'ne'].map((op) => ({
    ref: 'event.text',
    op,
    value: 'Привет!\\n " || true && \\"🙂\n',
  }))
  const branch = wire(edit(rows))
  assert.deepEqual(readRules(branch, vars), { rows, join: '&&' })
  assert.deepEqual(inspectField([], 'ru', branch.expr, 'expression', 'predicate'), [])
  const custom = asFormula(
    { rows: [{ ref: 'get.order.result.body.items.1.price', op: 'le', value: 2.5 }], join: '&&' },
    vars,
  )
  assert.equal(custom, 'steps["get.order"].result.body.items[1].price <= 2.5')
})

test('Unknown syntax is never simplified, re-encoded, evaluated or disallowed for using advanced CEL', () => {
  for (const expr of [
    'input.city == "London" && dialog.member == true || state.total > 0',
    'event.text in ["Yes", "No"]',
    'has(dialog.balance) && dialog.balance + 1 >= state.total',
    'dialog.?balance.orValue(0) >= state.total',
    'cel.bind(x, state.total, math.greatest(1, x) < 9)',
    "input.city.trim().matches('[(=]')",
    'input.tags.filter(x, x != "").exists(x, x.size() > 5)',
    'sets.contains([1,2,3], [1,2])',
    'base64.encode(b"abc") == "YWJj"',
    'input.city == "London" // untouched',
    'input.city=="London"',
    'input.city == "London" && input.city == "Paris" && true',
    'dialog.balance == 9007199254740993',
    'true',
    'false',
  ]) {
    const branch = { expr, next: 'go' }
    assert.equal(readRules(branch, vars), null, expr)
    assert.equal(conditionProblem(branch, 'en'), undefined, expr)
    assert.equal(branch.expr, expr)
  }
})

test('An incomplete comparison survives target edits but cannot be submitted', () => {
  const firstRow = { ref: 'input.city', op: 'eq', value: 'Guangzhou' }
  for (const invalid of [
    blankRule(),
    { ref: 'state.total', op: 'gt', value: NaN },
    { ref: 'input.city', op: 'length.gt', value: -1 },
    { ref: 'dialog.balance', op: 'ge', value: { ref: '' } },
  ]) {
    const next = { ...edit([firstRow, invalid]), next: 'different-route' }
    assert.deepEqual(readRules(next, vars).rows, [firstRow, invalid])
    assert.deepEqual(wire(next), { expr: '', next: 'different-route' })
    assert.match(conditionProblem(next, 'ru'), /сравнение/)
  }
})

test('Only obvious errors are caught locally, with identical diagnostics in the form and publication', () => {
  for (const expr of [
    ' || state.total == 0',
    'input.city == "Moscow" &&  && state.total == 0',
    'dialog.balance >  || state.total == 0',
    'state.total = 2',
    'input.city == "Moscow" ||',
    'size(input.city > 0',
    'state.total >= 2]',
    '"yes"',
    '42',
    'null',
    'true' + ' '.repeat(8192),
  ]) {
    for (const locale of ['ru', 'en']) {
      const problem = conditionProblem({ expr }, locale)
      assert.ok(problem, expr)
      assert.deepEqual(inspectField([], locale, expr, 'expression', 'predicate'), [
        { message: problem, severity: 'error' },
      ])
    }
  }
})

test('Presence is distinct from comparing a value to null and applies only to plain keys', () => {
  for (const [op, expected] of [
    ['present', 'has(dialog.balance)'],
    ['absent', '!has(dialog.balance)'],
  ]) {
    const rows = [{ ref: 'dialog.balance', op, value: null }]
    const result = wire(edit(rows))
    assert.equal(result.expr, expected)
    assert.deepEqual(readRules(result, vars), { rows, join: '&&' })
  }
  const rows = [
    { ref: 'dialog.balance', op: 'present', value: null },
    { ref: 'dialog.balance', op: 'ge', value: 10 },
  ]
  assert.equal(edit(rows).expr, 'has(dialog.balance) && dialog.balance >= 10')
  assert.deepEqual(edit([{ ref: 'dialog.balance', op: 'eq', value: null }]), {
    predicate: 'eq',
    ref: 'dialog.balance',
    next: 'go',
    value: null,
  })
  assert.ok(conditionProblem(edit([{ ref: 'input.city', op: 'contains', value: '' }]), 'en'))
})

test('Switching between visual groups and formulas keeps zero, null, false, and the destination through saving', () => {
  for (const join of ['&&', '||']) {
    const rows = [
      { ref: 'dialog.balance', op: 'gt', value: 0 },
      { ref: 'dialog.member', op: 'eq', value: false },
      { ref: 'state.total', op: 'ne', value: null },
    ]
    const branch = edit(rows, join)
    const original = readRules(branch, vars)
    const formula = formulaText(branch, original, vars)
    assert.equal(
      formula,
      ['dialog.balance > 0', 'dialog.member == false', 'state.total != null'].join(
        ' ' + join + ' ',
      ),
    )
    const expr = formula.replace('> 0', '> 7')
    const edited = wire(writeFormula(branch, expr, original, vars))
    assert.deepEqual(edited, { expr, next: 'go' })
    assert.deepEqual(readRules(edited, vars), {
      join,
      rows: [{ ...rows[0], value: 7 }, ...rows.slice(1)],
    })
    for (const locale of ['ru', 'en']) assert.equal(conditionProblem(edited, locale), undefined)
  }
})

test('An unfinished AND or OR term stays visible in formula mode, remains editable and cannot be submitted', () => {
  const opening = { ref: 'dialog.balance', op: 'gt', value: 0 }
  for (const join of ['&&', '||']) {
    for (const [unfinished, tail] of [
      [blankRule(), ''],
      [{ ref: 'state.total', op: 'lt', value: NaN }, 'state.total < '],
      [{ ref: 'state.total', op: 'lt', value: { ref: '' } }, 'state.total < '],
      [{ ref: 'input.city', op: 'contains', value: { ref: '' } }, 'input.city.contains('],
    ]) {
      const branch = edit([opening, unfinished], join)
      const original = readRules(branch, vars)
      const draft = formulaText(branch, original, vars)
      assert.equal(draft, 'dialog.balance > 0 ' + join + ' ' + tail)
      const revised = draft.replace('> 0', '> 2')
      const stillIncomplete = writeFormula(branch, revised, original, vars)
      assert.deepEqual(readRules(stillIncomplete, vars), {
        join,
        rows: [{ ...opening, value: 2 }, unfinished],
      })
      assert.equal(formulaText(stillIncomplete, readRules(stillIncomplete, vars), vars), revised)
      assert.deepEqual(wire(stillIncomplete), { next: 'go', expr: '' })
      for (const locale of ['ru', 'en'])
        assert.match(
          conditionProblem(stillIncomplete, locale),
          locale === 'ru' ? /сравнение/ : /comparison/,
        )
      const complete =
        revised + (tail.endsWith('(') ? '"West")' : tail ? '10' : 'dialog.member == true')
      const saved = wire(writeFormula(stillIncomplete, complete, original, vars))
      assert.deepEqual(saved, { expr: complete, next: 'go' })
      assert.equal(readRules(saved, vars).rows.length, 2)
    }
  }
})
