"""Orders reads the container and prices with the pricing library."""

import shop.container.build
from pricing import quote
from shop.container import get_container


def place() -> object:
    shop.container.build.build()
    return get_container(), quote()
