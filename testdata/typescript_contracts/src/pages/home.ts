import type { TreesQuery } from '../graphql/generated/schema'
import { fakeTree } from '../mocks/generated/fakes'

export function firstTree(data: TreesQuery): string {
  return data.trees[0]?.id ?? fakeTree.id
}
