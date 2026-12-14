import { Inject, Injectable } from '@nestjs/common';

export const HEAT = 'HEAT';

@Injectable()
export class Oven {
  constructor(@Inject(HEAT) private readonly degrees: number) {}

  heat(): number {
    return this.degrees;
  }
}
