import { plant } from './beds';
import { buildContainer } from './ioc';

function main(): void {
  plant(buildContainer());
}

main();
