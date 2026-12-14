from lagom import Container

from quarry.stones import Sieve


def sift(carts: Container) -> Sieve:
    return carts[Sieve]
