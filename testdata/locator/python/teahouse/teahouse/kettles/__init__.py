from flask import current_app


def boil() -> str:
    return current_app.extensions["kettle"].boil()
