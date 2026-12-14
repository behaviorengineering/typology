from lagom import Container

from quarry.stones import Cart

carts = Container()
carts[Cart] = Cart()
