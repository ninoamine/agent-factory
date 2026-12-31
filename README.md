# agent-factory

One local app for spec-driven development: write a spec, build it in small tasks, verify every requirement. It works with any model, from hosted ones such as Claude, GPT and Gemini to open-source ones on your own computer.

Version 3 is a rewrite from zero, built one feature at a time. **It does all the steps of the roadmap:** connect a model, turn a description of a feature into a spec you approve, build that spec in small tasks, run your project's checks after each one, commit it, and verify the code against every requirement. The [roadmap](specs/roadmap.md) lists the features, each with its spec.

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

### One model for thinking, one for coding

One model does everything until you choose **Choose a coding model** on the Model page. From then on, the coding model builds and corrects the tasks, and the first one, the thinking model, writes specs, splits them into tasks and runs Verify. They can come from different providers. The code is then checked by another model than the one that wrote it.

### A backup when a model fails

Under each model, **Choose a backup** picks another one that takes over when the first gives an error, does not answer, or gives an answer the app cannot use. The page then says so, and why. The next request tries the first model again. A server that is silent, instead of refusing, counts as failed after 15 minutes (5 with the Anthropic protocol), because slow models need the time.

The backup gets the same specs and project files as the model it replaces, so choose one you may send them to.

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

Choose **New spec**, then one of two ways to describe your feature:

- **Write it myself:** describe it in your own words.
- **Guide me:** type your idea in a sentence, and the model asks a few questions about it, one at a time, with answers to choose from. Skip what you do not know. Your answers become a description you can edit. The standard questions work without the model, or when it is slow.

The model then drafts numbered requirements and lists what it is unsure about as questions. Answer them, ask for changes, or edit the text yourself; the app shows what each change did and can undo it.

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
- They see the files on disk, committed or not. If your tool only looks at commits, commit in the first line: `git add -A && (git diff --cached --quiet || git commit -m "Try it")`. The app combines these commits into one later.

## Commit it, or undo it

This needs a git repository. Once a task's checks pass, **Commit T1** opens the Changes page: the branch, what changed since the last commit, and a message to edit. The task's own files are selected; anything else you changed is listed, and stays uncommitted unless you select it. Nothing is ever pushed.

Commits that your checks made with the message in your commands are temporary. They are combined into the new commit, as long as no remote has them. Every other commit is left alone.

**Undo this task** puts the files back as they were before it, after showing you what that changes. Your own later changes in the same files stay. When they are in the same place, nothing is written and you are told which file it is.

## Verify it

Tests that pass do not say that the spec is met. On the spec, choose **Verify**: the model reads the code of the project, not of one task, against each requirement, one at a time, and answers met, not met or cannot tell. It quotes the lines that prove it, and the app shows only quotes that really are in your files. **Correct it** takes what is missing to the task that built the requirement, or to the list of tasks when none did.

The list of specs shows how far each one is: **Draft**, **Approved**, **Implemented** once all its tasks are done, and **Done** once every requirement is met too. When the model cannot tell, or is wrong, **Mark as met** lets you decide. The same status is in the header of `specs/<name>/spec.md`, so git has it too: commit the file when it changes. The verdicts themselves stay in your browser.

A model can still be wrong, small ones more often, so read the quotes. Each requirement is one request that holds the project's files, up to half of the model's context, which counts if you pay per token.

## Your data

- The connections are saved in `~/.agent-factory/settings.json`, readable only by you. Set `AGENT_FACTORY_HOME` to use another folder. An API key, if you enter one, is stored there as plain text. The commands that check each project are kept there too, never in the project. So are the earlier versions of the files each task changed, to undo it.
- The app answers only on your own computer and sends your messages only to the models you connect. With a hosted model, that means they leave your computer. To write a spec, or to ask you questions about it, the model gets your idea or description, the project's README and the titles of its other specs. To split, build and verify it, the model gets the spec, the tasks and the project's files, except the ones git ignores and the ones that usually hold secrets, such as `.env`. With a separate coding model, each one gets only what its own steps need, and both get the project's files. After a failed check the model that builds also gets part of the output, which you can read and edit first.

## Work on it

```sh
npm run typecheck
npm test
```

Each feature has its spec in `specs/<feature>/spec.md`. Tests carry the number of the requirement they check.
