import { useCallback, useEffect, useState, type ReactNode } from 'react'

export function useRoute() {
  const [path, setPath] = useState(window.location.pathname)
  useEffect(() => {
    const sync = () => setPath(window.location.pathname)
    window.addEventListener('popstate', sync)
    return () => window.removeEventListener('popstate', sync)
  }, [])
  const go = useCallback((to: string, replace = false) => {
    if (to === window.location.pathname) return
    window.history[replace ? 'replaceState' : 'pushState'](null, '', to)
    setPath(to)
    window.scrollTo(0, 0)
  }, [])
  return { path, go }
}

export function Link({ to, go, className, children }: { to: string; go: (to: string) => void; className?: string; children: ReactNode }) {
  return (
    <a
      href={to}
      className={className}
      onClick={(e) => {
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
        e.preventDefault()
        go(to)
      }}
    >
      {children}
    </a>
  )
}
