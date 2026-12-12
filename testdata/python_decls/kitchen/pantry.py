"""The pantry and its shelves."""

import logging
import sys

from injector import Injector

logger = logging.getLogger(__name__)
container = Injector()
timeout = 30
shelf_limit: int = 12
retries, backoff = 3, 1.5
_hidden = Injector()

type Basket = list[str]

try:
    import orjson as fast_json
except ImportError:
    fast_json = None

if sys.version_info >= (3, 11):

    def restock() -> None:
        pass


def stock() -> int:
    local_total = 1

    def count_shelf() -> int:
        return local_total

    class Crate:
        pass

    return count_shelf()


class Larder:
    capacity = 4

    def open_door(self) -> None:
        pass
