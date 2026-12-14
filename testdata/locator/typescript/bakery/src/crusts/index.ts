import { autoInjectable, singleton } from 'tsyringe';
import { Oven } from '../ovens';

@singleton()
@autoInjectable()
export class Crust {
  constructor(private readonly oven?: Oven) {}

  crisp(): string {
    return this.oven?.bake() ?? '';
  }
}
