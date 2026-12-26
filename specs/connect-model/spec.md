---
id: connect-model
title: Connect a local model
depends_on: []
---
# Connect a local model

## Goal

You open agent-factory on a project folder, connect the model running on your computer, and see it answer, without editing a file or paying for an API.

## Requirements

- R1 `agent-factory [folder]` MUST start a web server for that folder (the current folder by default), print its address and open it in the browser. `--port` changes the port and `--no-open` leaves the browser closed.
- R2 The server MUST listen on the loopback address only, and MUST refuse a request whose `Host` is not a loopback name or whose `Origin` is another site.
- R3 The app MUST look for running model servers at the default local addresses of colibri, Ollama and LM Studio when asked, and list the models each one offers.
- R4 A server at another address MUST be connectable by typing its address, with or without `/v1`, and an optional API key.
- R5 The chosen connection MUST be kept in `~/.agent-factory/settings.json` (or in `AGENT_FACTORY_HOME`), readable only by its owner, and used again at the next start.
- R6 The API key MUST never be sent to the browser, and MUST NOT be reused when the server address changes.
- R7 A test message MUST be answered on screen as the text arrives. Reasoning text is shown apart from the answer.
- R8 Stop MUST end the request at the model server as well as on screen.
- R9 After an answer, the app MUST show how long it took, and the tokens and speed when the server reports token counts.
- R10 A slow model MUST NOT be cut off while the server keeps the connection alive. A request with no data at all for 15 minutes ends with an error.
- R11 A failure MUST say what happened and what to do: server not running, key rejected, unknown model, message too long, answer cut off.
- R12 The connected model's state (reachable or not) MUST be visible, and MUST be checked without running the model.

## Out of scope

- Installing or starting a model server.
- Several connections, or a model per step.
- Anything that writes to the project folder.
