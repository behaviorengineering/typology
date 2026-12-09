declare function inject(token: unknown): MethodDecorator;

export class InjectsToken {
    @inject(ServiceToken)
    service!: unknown;
}