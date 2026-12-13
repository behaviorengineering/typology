import container, { Runtime } from '../runtime/container';
import * as rt from '../runtime';
import '../sprinklers/sprinkler';

const runtime: Runtime = new Runtime();
rt.boot(runtime);
rt.container.get<string>('db');
console.log(container);
