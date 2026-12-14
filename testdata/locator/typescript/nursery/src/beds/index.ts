import type { Container } from 'inversify';
import type { Seed } from '../seeds';
import { TYPES } from '../types';

export function plant(container: Container): number {
  return container.get<Seed>(TYPES.Seed).sow();
}
