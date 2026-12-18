import test from 'node:test'
import assert from 'node:assert/strict'
import { initialDraft } from '../src/model.ts'
import { canConnect, connect, draftToFlow, newAction, newTrigger, removeItems } from '../src/flow/adapters.ts'

function fixture(type = 'api_poll') {
  const a = newAction([])
  const t = newTrigger([])
  return { ...initialDraft(type), actions: [a, newAction([a])], triggers: [t, newTrigger([t])] }
}

test('existing webhook and poll drafts derive a fixed pipeline without modifying settings', () => {
  for (const type of ['api_poll', 'webhook']) {
    const draft = fixture(type)
    const before = structuredClone(draft)
    const { nodes, edges } = draftToFlow(draft)
    assert.equal(nodes.length, 6)
    assert.deepEqual(nodes.filter(n => !n.deletable).map(n => n.id), ['source', 'mapping'])
    assert.equal(edges.length, 3)
    assert.ok(edges.every(e => !e.deletable))
    assert.deepEqual(draft, before)
  }
})

test('only unique trigger to action connections survive a draft round trip', () => {
  const draft = fixture()
  const link = { source: 'trigger:trg_1', target: 'action:act_1' }
  assert.equal(canConnect(draft, { ...link, source: 'mapping' }), false)
  assert.equal(canConnect(draft, { ...link, target: 'action:missing' }), false)
  Object.assign(draft, connect(draft, link))
  assert.deepEqual(connect(draft, link), {})
  Object.assign(draft, connect(draft, { ...link, source: 'trigger:trg_2' }))
  Object.assign(draft, connect(draft, { ...link, target: 'action:act_2' }))
  draft.layout = { nodes: { [link.target]: { x: 45, y: -22, collapsed: true } } }
  const { nodes, edges } = draftToFlow(JSON.parse(JSON.stringify(draft)))
  assert.equal(edges.filter(e => e.deletable).length, 3)
  const target = nodes.find(n => n.id === link.target)
  assert.deepEqual(target.position, { x: 45, y: -22 })
  assert.equal(target.data.collapsed, true)
  assert.deepEqual(removeItems(draft, [], [link]).triggers.map(t => t.actions), [['act_2'], ['act_1']])
  const removed = removeItems(draft, [link.target], [])
  assert.deepEqual(removed.triggers.map(t => t.actions), [['act_2'], []])
  assert.deepEqual(removed.layout.nodes, {})
  assert.equal(removed.actions.length, 1)
})
