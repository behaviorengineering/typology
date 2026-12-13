from orchard.rest import Crate
from orchard.rpc import HarvestStub


def serve(stub: HarvestStub) -> Crate:
    return Crate(id="1")
