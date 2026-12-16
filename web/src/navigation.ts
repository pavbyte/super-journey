import { Activity, Cable, Database, Inbox, KeyRound, LayoutDashboard, Send } from 'lucide-react'

export const navigation = [
  { tab: 'Overview', slug: 'overview', label: 'Overview', icon: LayoutDashboard },
  { tab: 'Events', slug: 'events', label: 'Incoming events', icon: Activity },
  { tab: 'Delivery jobs', slug: 'deliveries', label: 'Outgoing deliveries', icon: Send },
  { tab: 'Sources', slug: 'sources', label: 'Event sources', icon: Inbox },
  { tab: 'Credentials', slug: 'credentials', label: 'Credentials', icon: KeyRound },
  { tab: 'Proxies', slug: 'proxies', label: 'Proxies', icon: Cable },
  { tab: 'Infrastructure', slug: 'storage', label: 'Data storage', icon: Database },
] as const
export type Tab = (typeof navigation)[number]['tab']
