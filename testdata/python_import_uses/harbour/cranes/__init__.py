import harbour.runtime
import harbour.runtime.wiring as wiring


def lift():
    harbour.runtime.get_container().db
    return wiring.build()
