import { TextField, SegmentedControl } from '@radix-ui/themes'
import { fieldLabel } from './layout'
import { useState } from 'react'
import { CurlImport } from './CurlImport'
import type { EditorProps } from './Request'
import { Choice } from './Shared'
import { methods } from './helpers'

export function PollCardFields({ draft, change, ...props }: EditorProps) {
  const [mode, setMode] = useState<'url' | 'curl'>('url')
  return (
    <>
      <div className="grid gap-1.5"><span>Mode</span><SegmentedControl.Root className="nodrag" value={mode} aria-label="Request input mode" onValueChange={value => setMode(value === 'curl' ? 'curl' : 'url')}>
        <SegmentedControl.Item value="url">URL</SegmentedControl.Item>
        <SegmentedControl.Item value="curl">cURL</SegmentedControl.Item>
      </SegmentedControl.Root></div>
      {mode === 'url' ? (
        <>
          <label className={fieldLabel}>
            URL
            <TextField.Root className="nodrag min-w-0" type="url" value={draft.url} placeholder="https://…" onChange={event => change({ url: event.target.value })} />
          </label>
          <Choice label="Method" value={draft.method} options={methods} onChange={method => change({ method })} />
        </>
      ) : (
        <CurlImport inline target="poll" apply={change} {...props} />
      )}

    </>
  )
}
