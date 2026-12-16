import test from 'node:test'
import assert from 'node:assert/strict'
import { initialDraft } from '../src/model.ts'
import {
  actionCard, canConnect, changeLink, flowCards, flowLinks, layoutCards,
  newAction, newTrigger, removeAction, triggerCard,
} from '../src/components/flowModel.ts'

test('only trigger to action links edit a draft, with independent links to shared actions', () => {
  const action = newAction([])
  const first = newTrigger([])
  const second = newTrigger([first])
  const draft = { ...initialDraft('api_poll'), triggers: [first, second], actions: [action] }
  const from = triggerCard(first.id)
  const other = triggerCard(second.id)
  const to = actionCard(action.id)
  assert.equal(canConnect(draft, 'mapping', to), false)
  assert.equal(canConnect(draft, from, actionCard('missing')), false)
  assert.equal(changeLink(draft, 'source', 'mapping', false), draft)

  const linked = changeLink(changeLink(draft, from, to, true), other, to, true)
  assert.deepEqual(linked.triggers.map(trigger => trigger.actions), [[action.id], [action.id]])
  assert.deepEqual(draft.triggers.map(trigger => trigger.actions), [[], []])
  assert.equal(changeLink(linked, from, to, true), linked)
  const unlinked = changeLink(linked, from, to, false)
  assert.deepEqual(unlinked.triggers.map(trigger => trigger.actions), [[], [action.id]])
  assert.deepEqual(removeAction(linked, action.id).triggers.map(trigger => trigger.actions), [[], []])
  assert.equal(flowLinks(linked).filter(link => link.editable).length, 2)
})

test('layout keeps moved cards and fits new cards around them', () => {
  const first = newTrigger([])
  const second = newTrigger([first])
  const draft = { ...initialDraft('webhook'), triggers: [first, second] }
  const cards = flowCards(draft, 'Alerts')
  assert.equal(cards[0].detail, 'Webhook')
  assert.equal(cards[1].detail, 'Optional · not configured')
  const defaultPositions = layoutCards(cards, {})
  const from = triggerCard(first.id)
  const other = triggerCard(second.id)
  const moved = { x: defaultPositions[from].x, y: 20 }
  const positions = layoutCards(cards, { [from]: moved, 'action:removed': { x: 1, y: 2 } })
  assert.deepEqual(positions[from], moved)
  assert.ok(positions[other].y - moved.y >= 100)
  assert.equal(positions['action:removed'], undefined)
})
