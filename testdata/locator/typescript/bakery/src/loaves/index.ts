import { container } from 'tsyringe';
import { Oven } from '../ovens';

export function loaf(): string {
  return container.resolve(Oven).bake();
}
