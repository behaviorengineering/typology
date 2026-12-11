"""Billing imports a sibling package by name, and one import climbs too far."""

from .. import orders

try:
    from ...outside import thing
except ImportError:
    thing = None


def bill() -> object:
    return orders.place(), thing
