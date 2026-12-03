declare function inject(token: unknown): MethodDecorator;
declare function pickToken(): unknown;

export class ComputedInject {
    @inject(pickToken())
    service!: unknown;
}