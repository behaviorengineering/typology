export type { Harvest } from './harvest_pb'

export function totalKilograms(harvests: { kilograms: number }[]): number {
  return harvests.reduce((sum, h) => sum + h.kilograms, 0)
}
