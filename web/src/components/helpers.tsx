import { useState } from 'react'
export const methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']

export function useTask() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  function clear() {
    setNote('')
    setError('')
  }
  async function run(task: () => Promise<string | void>) {
    if (busy) return
    clear()
    setBusy(true)
    try {
      setNote((await task()) || '')
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Request failed')
    } finally {
      setBusy(false)
    }
  }
  const feedback = busy ? (
    <p role="status" className="rounded-md bg-zinc-800 p-2">
      Working…
    </p>
  ) : error ? (
    <p role="alert">{error}</p>
  ) : note ? (
    <p role="status" className="rounded-md bg-emerald-950 p-3 text-emerald-200">
      {note}
    </p>
  ) : null
  return { run, busy, feedback, clear }
}
export function toggle<T>(list: T[], value: T) {
  return list.includes(value) ? list.filter((x) => x !== value) : [...list, value]
}
export function replace<T>(list: T[], i: number, value?: T) {
  const next = list.slice()
  if (value === undefined) next.splice(i, 1)
  else next[i] = value
  return next
}
