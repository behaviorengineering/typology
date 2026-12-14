import { INestApplication } from '@nestjs/common';
import { Oven } from '../oven/oven.service';

export function check(app: INestApplication): number {
  return app.get(Oven).heat();
}
