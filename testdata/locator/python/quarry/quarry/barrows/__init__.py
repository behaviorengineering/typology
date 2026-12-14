from lagom import injectable

from quarry.stones import Cart


def push(cart: Cart = injectable) -> Cart:
    return cart
