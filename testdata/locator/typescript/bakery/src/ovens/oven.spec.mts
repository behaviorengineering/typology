import { container } from 'tsyringe';
import { Oven } from './index';

// A test may look services up; typology doesn't read it as production code.
export const oven = container.resolve(Oven);
