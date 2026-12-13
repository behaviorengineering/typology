export type Maybe<T> = T | null

export type Tree = {
  id: string
  variety: Maybe<string>
}

export type TreesQuery = { trees: Array<Tree> }
