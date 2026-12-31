---
id: connect-model
title: Connect a model
depends_on: []
---
# Connect a model

## Goal

You open agent-factory on a project folder, connect the model you want, hosted or running on your computer, and see it answer, without editing a file.

## Requirements

- R1 `agent-factory [folder]` MUST start a web server for that folder (the current folder by default), print its address and open it in the browser. `--port` changes the port and `--no-open` leaves the browser closed.
- R2 The server MUST listen on the loopback address only, and MUST refuse a request whose `Host` is not a loopback name or whose `Origin` is another site.
- R3 The app MUST look for running model servers at the default local addresses of colibri, Ollama and LM Studio when asked, and list the models each one offers.
- R4 A server at another address MUST be connectable by typing its address, with or without `/v1`, whether it speaks the OpenAI or the Anthropic protocol, and an optional API key. An internet address typed without `http://` or `https://` uses https.
- R5 The chosen connection MUST be kept in `~/.agent-factory/settings.json` (or in `AGENT_FACTORY_HOME`), readable only by its owner, and used again at the next start.
- R6 The API key MUST never be sent to the browser, and MUST NOT be reused when the server address changes. A key found in the environment MUST NOT be used.
- R7 A test message MUST be answered on screen as the text arrives. Reasoning text is shown apart from the answer.
- R8 Stop MUST end the request at the model server as well as on screen.
- R9 After an answer, the app MUST show how long it took, and the tokens and speed when the server reports token counts.
- R10 A slow model MUST NOT be cut off while the server keeps the connection alive. A request with no data at all for 15 minutes (5 with the Anthropic protocol) ends with an error.
- R11 A failure MUST say what happened and what to do: server not running, key rejected, no credit left, unknown model, message too long, answer cut off or declined. A reason that the server gives in the middle of an answer MUST be shown. Without one, the app says how long the answer ran and how much of it came.
- R12 The connected model's state (reachable or not) MUST be visible, and MUST be checked without running the model.
- R13 Hosted providers MUST be offered by name: Anthropic, DeepSeek, Google Gemini, Groq, Mistral, OpenAI and OpenRouter. Picking one takes only an API key, and the app says that messages go to that provider, which may charge for them.
- R14 The Anthropic API MUST be spoken directly, not through an OpenAI-compatible layer, with the same streaming, reasoning, Stop, figures and errors as the others.
- R15 A long list of models MUST be searchable, and models that the provider marks as unable to chat MUST be left out.
- R16 A second model MAY be chosen for coding, from any server. It builds and corrects the tasks. The first one, the thinking model, writes and revises specs, splits them into tasks and verifies the code. Without a coding model, the thinking model MUST do everything, and a connection saved before there were two MUST keep working.
- R17 Each model MUST be changeable without touching the other, and all but the thinking model removable. A saved key MAY serve every model, but only at the address it was entered for.
- R18 Each page MUST show the model it uses and whether it can be reached. The Model page shows them all, and can send a test message to each.
- R19 The thinking and the coding model MAY each have a backup. When a model gives an error, does not answer, or gives an answer the app cannot use, its backup MUST start that piece of work again and finish the request. The next request tries the first model again.
- R20 The app MUST say when a backup took over and why, and when both failed. Stop, a "not met" or "cannot tell" verdict and a test message never bring in the backup. Nothing is sent to a backup that was not chosen.
- R21 Opening another page of the app MUST NOT stop an answer or a run of the checks. The sidebar MUST show what is still going on and what has finished since, with a link to its page, where the result waits. Closing or reloading the browser page still ends them.

## Out of scope

- Installing or starting a model server.
- Azure, Amazon Bedrock and Google Vertex sign-in. A gateway in front of them can be typed as an address.
- More than these models, or a different one for each spec or task.
- Anything that writes to the project folder.
