"""Billing imports the orders package by name from its parent."""

from shop import orders


def bill() -> object:
    return orders.place()
