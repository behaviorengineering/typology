export interface Settings {
  name: string;
}

export class Runtime {
  db = {};
  clock = {};

  get<T>(token: string): T {
    return token as unknown as T;
  }
}

export const container = new Runtime();

export function boot(runtime: Runtime): Runtime {
  return runtime;
}

export default container;

export enum Season {
  Spring = 'spring',
  Autumn = 'autumn',
}
