export const componentType = 'application/x-ingestra-component'
export const components = {
  api_poll: ['Ingress', 'API poll', '↻'],
  webhook: ['Ingress', 'Webhook', '↳'],
  mapping: ['Transform', 'Field mapping', '{}'],
  trigger: ['Logic', 'Trigger', '◇'],
  action: ['Delivery', 'HTTP action', '↗'],
} as const
export type ComponentKey = keyof typeof components
