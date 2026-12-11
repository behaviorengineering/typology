"""Catalog imports each neighbour from a different kind of block."""

from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from billing import ping as billing_ping

try:
    import audit
except ImportError:
    audit = None


def price() -> str:
    from ledger import ping

    return ping()


async def notify(session) -> None:
    async with session:
        from mailer import ping

        ping()


def track(event: str) -> None:
    match event:
        case "sale":
            import tracker

            tracker.ping()
        case _:
            pass
