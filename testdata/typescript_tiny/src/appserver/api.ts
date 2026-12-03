import express from "express"
import type { Row } from "../appboard/models"

export function serve(): express.Express {
  const app = express()
  app.get("/rows/:id", (_req, res) => {
    const row: Row = { id: "1", title: "demo" }
    res.json(row)
  })
  return app
}
