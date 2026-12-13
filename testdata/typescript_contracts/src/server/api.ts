import type { paths } from '../rest/generated/types'
import { totalKilograms } from '../proto'

export type HarvestRoute = keyof paths

export function report(weights: { kilograms: number }[]): number {
  return totalKilograms(weights)
}
