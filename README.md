# agent-factory

One local app for spec-driven development: write a spec, build it in small tasks, verify every requirement. It is made to be fully usable with a free model running on your own computer.

Version 3 is a rewrite from zero, built one feature at a time. **Today it does the first step only:** open the app on a project, connect a local model and send it a message. The [roadmap](specs/roadmap.md) lists what comes next.

## Run it

You need [Node.js](https://nodejs.org) 22.18 or later.

```sh
git clone https://github.com/ninoamine/agent-factory
cd agent-factory
npm install
npm run build
npm start -- /path/to/your/project
```

The app opens at `http://127.0.0.1:4870`. Options: `--port <number>`, `--no-open`.

## Get a free model

Any server with an OpenAI-compatible API works. The app finds [colibri](https://github.com/JustVugg/colibri), Ollama and LM Studio by itself when they run at their default address. With colibri:

```sh
git clone https://github.com/JustVugg/colibri
cd colibri
./start-here.sh --list                  # every model, with its estimated speed on your computer
./start-here.sh --model bonsai-4b       # 1.2 GB: a quick first test
```

On Windows, use `START-HERE.bat` with the same options. Leave that window open, then choose **Look again** in agent-factory. For writing code, `qwen3-coder-q3` (13.8 GB) is colibri's coding model for computers with 16 GB of RAM.

### Without any model

`npm run demo` starts the app with a practice model that always gives the same scripted answer. Type the address it prints under **Another address**.

## Your data

- The connection is saved in `~/.agent-factory/settings.json`, readable only by you. Set `AGENT_FACTORY_HOME` to use another folder. An API key, if you enter one, is stored there as plain text.
- The app answers only on your own computer and sends your messages only to the model server you connect.

## Work on it

```sh
npm run typecheck
npm test
```

Each feature has its spec in `specs/<feature>/spec.md`. Tests carry the number of the requirement they check.
