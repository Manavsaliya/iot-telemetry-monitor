# AI-augmented engineering log

## What AI generated
Scaffolding for the Go backend and simulator, the MQTT ingest and SSE hub, TimescaleDB migrations, the React map UI (clustering, bubbles, drawer chart), Dockerfiles and compose files.

## What was verified by hand
- `go vet ./...` and `go test -race ./...` in `backend/` and `simulator/`; `tsc -b` and `oxlint` in `frontend/`.
- Stack run end to end in Docker; markers, bubbles and the drawer checked in the browser.

## Bugs the AI missed (found in review or use)
- Duplicate MQTT client IDs across simulated devices kicked each other off the broker.
- Clean-session reconnects dropped subscriptions until they were re-issued.
- SSE was buffered behind nginx until proxy buffering was turned off.
- Out-of-order readings moved `last_seen` backwards.
- Marker flicker: clusters and markers were re-created on every reading instead of reused by key.
- Detail drawer replayed its slide-in animation on every marker switch, which looked like a blink.
- Selected marker could sit under the drawer, hidden; the map now pans it clear.
- Two nearby device labels overlapped; labels now slide sideways or stack, with the stem still pointing at the device.

## Demo script (5 min)
1. `make up`, open the app, show the live map and bubbles.
2. Click a marker, show the drawer chart, switch markers (no blink).
3. Zoom out to show clusters; zoom in to show labels separating.
4. Stop the broker, show "Reconnecting", restart it, data resumes.
5. Change `SIM_DEVICE_COUNT` (max 5) and restart the simulator.
