from flask import current_app


def setting(name: str) -> str:
    return current_app.config[name]
