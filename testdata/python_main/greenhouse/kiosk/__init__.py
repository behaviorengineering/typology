"""A small screen by the door that shows bed moisture."""

from fastapi import FastAPI

app = FastAPI()


@app.get("/moisture")
def moisture() -> dict[str, int]:
    return {"north": 40}
