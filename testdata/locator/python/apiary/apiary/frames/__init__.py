from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from injector import Injector


def count(inj: "Injector") -> int:
    return 10
