export type GraphNode = {
  id: string
  path: string
  inDegree: number
  outDegree: number
  imports: string[]
  importedBy: string[]
  isHub: boolean
  isLeaf: boolean
  role?: string
  roleConfidence?: number
  modifiers?: string[]
  layer?: number
  doc?: string
  evidence?: string[]
  exportedDecls?: string[]
  exportedFuncs?: string[]
  isBoundary?: boolean
  boundaryKind?: 'slice' | 'library' | 'unowned' | string
  ownerId?: string
}

export type GraphEdge = {
  id: string
  source: string
  target: string
  roleKind?: string
  wrongWay?: boolean
  wrongWayReason?: string
  bindingStatus?: 'declared' | 'missing' | string
  boundaryKind?: string
  /** A cable with an unknown role at either end; never counts as wrong-way. */
  unclassified?: boolean
  /** A cable with a generated API package at either end; never counts as wrong-way. */
  contract?: boolean
  /** How the source uses a container it imports: locator, root or parameter. */
  containerCase?: 'locator' | 'root' | 'parameter' | string
  /** Set on a parameter cable that receives the whole runtime: whole_runtime. */
  advisory?: 'whole_runtime' | string
  /** The runtime fields and methods the source reads through the cable. */
  advisoryFields?: string[]
  /** Where advisoryFields came from: syntax (name matching) or typed (type checker). */
  precision?: 'syntax' | 'typed' | string
}

export type GraphUnread = {
  parseFailures?: number
  skippedFolderImports?: number
  unresolvedAliasImports?: number
  unresolvedRelativeImports?: number
}

export type PackageGraph = {
  nodes: GraphNode[]
  edges: GraphEdge[]
  slice?: string
  unread?: GraphUnread
}

export function pathToId(path: string): string {
  const s = path.replace(/^\.\//, '').replace(/\/$/, '')
  if (!s || s === '.') return 'root'
  return s.replaceAll('/', '__')
}

export function shortLabel(path: string): string {
  const s = path.replace(/^\.\//, '')
  if (s.startsWith('cmd/')) return s
  if (s.startsWith('internal/')) return s.slice('internal/'.length)
  const internalIndex = s.lastIndexOf('/internal/')
  if (internalIndex >= 0) return s.slice(internalIndex + '/internal/'.length)
  const parts = s.split('/')
  return parts[parts.length - 1] || s
}
