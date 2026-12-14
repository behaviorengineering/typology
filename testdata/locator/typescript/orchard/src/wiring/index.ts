import { container } from '../runtime';

export function wire(): void {
  container.register('ladder', {});
  container.get('ladder');
}
