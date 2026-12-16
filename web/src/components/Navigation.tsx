import { navigation } from '../navigation'
import { Blocks, PanelLeftClose, PanelLeftOpen } from 'lucide-react'
import { NavLink } from 'react-router-dom'
import * as Tooltip from '@radix-ui/react-tooltip'
import { IconButton } from '@radix-ui/themes'
import type { ReactElement } from 'react'

function Hint({ label, children }: { label: string; children: ReactElement }) {
  return <Tooltip.Root><Tooltip.Trigger asChild>{children}</Tooltip.Trigger>
    <Tooltip.Portal><Tooltip.Content side="right" sideOffset={8} className="z-50 rounded bg-white px-2.5 py-1.5 text-xs font-medium text-zinc-900 shadow-lg">
      {label}<Tooltip.Arrow className="fill-white" /></Tooltip.Content></Tooltip.Portal>
  </Tooltip.Root>
}

export function Navigation({ base, expanded, toggle, libraryOpen, toggleLibrary }: {
  base: string; expanded: boolean; toggle: () => void; libraryOpen: boolean; toggleLibrary?: () => void
}) {
  const item = 'flex min-h-9 items-center gap-3 rounded-md px-2 hover:bg-zinc-800 focus-visible:outline-neutral-300'
  const label = expanded ? '' : 'sr-only'
  return <Tooltip.Provider delayDuration={180}>
    <nav aria-label="Project" className={`z-20 flex h-full shrink-0 flex-col gap-1 border-r border-zinc-700 bg-zinc-900 p-1 text-neutral-300 ${expanded ? 'w-48 max-sm:absolute max-sm:shadow-xl max-sm:inset-y-0 max-sm:left-0' : 'w-11'}`}>
      <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto">
        {toggleLibrary && <Hint label="Components"><button type="button" className={item} onClick={toggleLibrary} aria-expanded={libraryOpen} aria-controls="component-library">
          <Blocks size={18} className="shrink-0" /><span className={label}>Components</span>
        </button></Hint>}
        {navigation.map(({ slug, label: title, icon: Icon }) =>
          <Hint key={slug} label={title}><NavLink to={base + '/' + slug} onClick={event => {
            if (expanded && window.innerWidth < 640 && !event.metaKey && !event.ctrlKey) toggle()
          }} className={item + ' text-neutral-300 aria-[current=page]:bg-zinc-800 aria-[current=page]:text-white'}>
            <Icon size={18} className="shrink-0" /><span className={label}>{title}</span>
          </NavLink></Hint>)}
      </div>
      <div className="shrink-0 border-t border-zinc-700 pt-1">
        <Hint label={expanded ? 'Collapse sidebar' : 'Expand sidebar'}>
          <IconButton variant="ghost" color="gray" type="button" aria-expanded={expanded} aria-label={expanded ? 'Collapse sidebar' : 'Expand sidebar'} onClick={toggle} className="!m-0 !size-9 !text-neutral-300">
            {expanded ? <PanelLeftClose size={18} /> : <PanelLeftOpen size={18} />}
          </IconButton>
        </Hint>
      </div>
    </nav>
  </Tooltip.Provider>
}
