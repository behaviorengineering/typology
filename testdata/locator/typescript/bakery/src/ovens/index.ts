import { inject, injectable } from 'tsyringe';

@injectable()
export class Oven {
  constructor(@inject('Flour') private readonly flour: string) {}

  bake(): string {
    return this.flour;
  }
}
