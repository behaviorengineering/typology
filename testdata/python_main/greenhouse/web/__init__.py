"""The greenhouse dashboard."""

from fastapi import FastAPI

from greenhouse.watering import water

app = FastAPI()


@app.post("/water/{bed}")
def water_bed(bed: str) -> None:
    water(bed)
