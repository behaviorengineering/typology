"""Orders reaches the container through a relative import."""

from . import helpers
from ..container import get_container


def place() -> object:
    return get_container(), helpers.total()
