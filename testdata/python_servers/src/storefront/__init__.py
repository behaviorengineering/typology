from flask import Blueprint

shop = Blueprint("shop", __name__)


@shop.route("/orders")
def list_orders():
    return "ok"
