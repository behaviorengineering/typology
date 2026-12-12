_handlers = []


def route(fn):
    _handlers.append(fn)
    return fn


@route
def on_order_placed(order_id: str) -> None:
    print(order_id)
