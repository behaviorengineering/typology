import { createContainer } from '../runtime';

function main(): void {
  const runtime = createContainer();
  runtime.register('ladder', {});
}

main();
