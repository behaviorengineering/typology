declare function Inject(token: unknown): ParameterDecorator;
declare const OrdersRepository: unique symbol;

export class OrdersService {
    constructor(@Inject(OrdersRepository) private readonly repo: unknown) {}
}
