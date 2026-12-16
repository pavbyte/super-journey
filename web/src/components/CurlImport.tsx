import { fieldLabel, nativeControl } from './layout'
import { Button } from '@radix-ui/themes'
import { useState } from 'react'
import type { Action, Draft } from '../model'
import type { EditorProps } from './Request'
import { importCurl } from './curl'
import { useTask } from './helpers'

type Props = Pick<EditorProps, 'client' | 'catalog' | 'onCredential' | 'setImporting'> & { inline?: boolean } &
  ({ target: 'poll'; apply: (patch: Partial<Draft>) => void } |
   { target: 'action'; apply: (patch: Partial<Action>) => void })

export function CurlImport(props: Props) {
  const [text, setText] = useState('')
  const { run, busy, feedback, clear } = useTask()
  function submit() {
    run(async () => {
      props.setImporting(true)
      try {
        const result = await importCurl(text, props.target, props.client, props.catalog.credentials)
        if (result.credential) props.onCredential(result.credential)
        if (props.target === 'poll' && result.target === 'poll') props.apply(result.patch)
        if (props.target === 'action' && result.target === 'action') props.apply(result.patch)
        setText('')
        return result.credential
          ? `Imported request and selected ${result.credential.name}. Review the fields below.`
          : 'Imported request. Review the fields below.'
      } finally {
        props.setImporting(false)
      }
    })
  }
  const fields = (
    <div className="grid min-w-0 content-start gap-4 gap-2">
        <p>
          Apply replaces the method, URL, headers, JSON body and authentication.
          {props.target === 'poll' ? ' Poll interval and proxy stay unchanged.' : ' Proxy and retry settings stay unchanged.'}
          {' '}Redirect flags are ignored.
        </p>
        <label className={fieldLabel}>
          curl command
          <textarea className={nativeControl}
            rows={4}
            autoComplete="off"
            spellCheck={false}
            autoCapitalize="off"
            placeholder={"curl --location 'https://api.example.com/alerts' \\\n  --header 'Accept: application/json'"}
            value={text}
            onChange={e => { clear(); setText(e.target.value) }}
          />
        </label>
        <p>
          Apply saves Authorization, X-API-Key or Basic auth as a project credential immediately.
          Remove other secrets before importing. No request is sent to the destination.
        </p>
        <div><Button variant="solid" size="2" className="nodrag" type="button" disabled={busy || !text.trim()} onClick={submit}>Apply</Button></div>
        {feedback}
    </div>
  )
  if (props.inline) return fields
  return (
    <details className="rounded-lg border border-zinc-700 bg-zinc-950/50 p-3" onToggle={e => {
      if (!e.currentTarget.open) { setText(''); clear() }
    }}>
      <summary className="cursor-pointer font-medium text-neutral-300">Paste curl</summary>
      {fields}
    </details>
  )
}
