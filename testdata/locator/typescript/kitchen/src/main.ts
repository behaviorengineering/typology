import { NestFactory } from '@nestjs/core';
import { KitchenModule } from './kitchen/kitchen.module';
import { Oven } from './oven/oven.service';

async function bootstrap(): Promise<void> {
  const app = await NestFactory.create(KitchenModule);
  app.get(Oven).heat();
  await app.listen(3000);
}

void bootstrap();
