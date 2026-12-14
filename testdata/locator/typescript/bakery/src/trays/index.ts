import type { DependencyContainer } from 'tsyringe';
import { Oven } from '../ovens';

export function stack(child: DependencyContainer): string {
  child.registerSingleton(Oven);
  return child.resolve(Oven).bake();
}
