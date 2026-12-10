export type Waiting = { id: string; name: string; what: string; canAnswer: boolean }
export type Here = { word: string; why: string; context?: number; fix?: string; overlap?: string }
export type Limit = { percent: number; carryTo?: string; when?: string }
export type Action = { label: string; isDone: boolean; why?: string }
export type PaneSession = { id: string; name: string; status: string; what: string; context?: number }
export type PaneCard = { ref: string; title: string; column: string; workspace: string; why?: string }
export type PaneIdea = { slug: string; name: string; open: number; forAgent: number; link: string }
export type PaneReview = { ref: string; title: string; group: string; link: string }
export type PaneService = { label: string; port?: number; isHealthy: boolean }
export type Snapshot = {
  sessions: PaneSession[]
  cards: PaneCard[]
  stack: PaneService[]
  ideas: PaneIdea[]
  reviews: PaneReview[]
  budget?: string
  at: number
}

declare module 'claude-code' {
  interface PluginState {
    'corgi-band': { waiting: Waiting[]; here: Here | null; actions: Action[]; limit: Limit | null; ideas: PaneIdea[]; hidden: string; snapshot: Snapshot | null }
  }
}
