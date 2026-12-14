from flask import g


def fill() -> str:
    return g.cup
