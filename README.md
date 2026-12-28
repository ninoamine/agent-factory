# agent-factory

One local app for spec-driven development: write a spec, build it in small tasks, verify every requirement. It works with any model, from hosted ones such as Claude, GPT and Gemini to open-source ones on your own computer.

Version 3 is a rewrite from zero, built one feature at a time. **Today it does the first five steps:** connect a model, turn a description of a feature into a spec you approve, build that spec in small tasks, run your project's checks after each one, and verify the code against every requirement. The [roadmap](specs/roadmap.md) lists what comes next.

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

## Connect a model

**Hosted.** Pick Anthropic, DeepSeek, Google Gemini, Groq, Mistral, OpenAI or OpenRouter, enter your API key, then pick a model. The provider may charge for what you use. Several have a free allowance with daily limits; check whether they train on what you send before using it on private code.

**On this computer.** Ollama, LM Studio and colibri are found by themselves when they run at their default address.

**Anything else.** Type the address of any server that is compatible with the OpenAI or the Anthropic API: a company gateway, vLLM, LiteLLM, another provider.

### Test with open-source models at no cost

[colibri](https://github.com/JustVugg/colibri) runs open-source models on a small computer:

```sh
git clone https://github.com/JustVugg/colibri
cd colibri
./start-here.sh --list                  # every model, with its estimated speed on your computer
./start-here.sh --model bonsai-4b       # 1.2 GB: a quick first test
```

On Windows, use `START-HERE.bat` with the same options. Leave that window open, then choose **Look again** in agent-factory. For writing code, `qwen3-coder-q3` (13.8 GB) is colibri's coding model for computers with 16 GB of RAM.

### Without any model

`npm run demo` starts the app with a practice model that always gives the same scripted answer. Type the address it prints under **Another address**.

## Write a spec

Choose **New spec** and describe one feature in your own words. The model drafts numbered requirements and lists what it is unsure about as questions. Answer them, ask for changes, or edit the text yourself; the app shows what each change did and can undo it.

Nothing is written until you choose **Save draft** or **Approve**. The spec is then a Markdown file in your project, `specs/<name>/spec.md`, to commit like the rest. It can be approved once no question is open.

## Build it

On an approved spec, choose **Tasks**. The model splits the spec into small tasks, saved in `specs/<name>/tasks.md`, and the app says which requirements no task covers.

Then build one task at a time. The model proposes the files to create, change or delete, and you see every line before **Accept** writes them. If something is wrong, say what, before or after accepting. Working in a git repository lets you go back.

## Check it

After Accept, the task's page runs your own commands: install, build, test, one per line, up to the first that fails. For example:

```sh
npm install
npm test
```

When one fails, **Correct the task** gives the model the lines of the output that explain why, and it proposes a correction to review like any other. If the cause is on your computer, such as a missing `.env`, it can tell you what to do instead.

- The commands run with your rights, like in a terminal, and that includes code the model wrote. Read a change before you accept and run it.
- They cannot ask you anything while they run, and Stop ends all they started.
- They see the files on disk, committed or not. If your tool only looks at commits, commit in the first line: `git add -A && (git diff --cached --quiet || git commit -m "Try T1")`.

## Verify it

Tests that pass do not say that the spec is met. On the tasks page, choose **Verify**: the model reads the code against each requirement, one at a time, and answers met, not met or cannot tell. It quotes the lines that prove it, and the app shows only quotes that really are in your files. **Correct it** takes what is missing to the task that built the requirement, or to the list of tasks when none did.

A model can still be wrong, small ones more often, so read the quotes. Each requirement is one request that holds the project's files, up to half of the model's context, which counts if you pay per token.

## Your data

- The connection is saved in `~/.agent-factory/settings.json`, readable only by you. Set `AGENT_FACTORY_HOME` to use another folder. An API key, if you enter one, is stored there as plain text. The commands that check each project are kept there too, never in the project.
- The app answers only on your own computer and sends your messages only to the model you connect. With a hosted model, that means they leave your computer. To write a spec, the model gets your description, the project's README and the titles of its other specs. To split, build and verify it, the model gets the spec, the tasks and the project's files, except the ones git ignores and the ones that usually hold secrets, such as `.env`. After a failed check it also gets part of the output, which you can read and edit first.

## Work on it

```sh
npm run typecheck
npm test
```

Each feature has its spec in `specs/<feature>/spec.md`. Tests carry the number of the requirement they check.
