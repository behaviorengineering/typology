from harbour import runtime

from ..runtime import wiring


def moor(rt: runtime.Runtime) -> None:
    print(rt.db)
    wiring.build()
