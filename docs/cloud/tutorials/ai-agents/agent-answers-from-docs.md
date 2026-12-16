---
title: Get answers from the Kube-DC docs through your agent
description: The Kube-DC MCP server includes docs tools, so an AI agent can answer platform questions from the published docs instead of from memory. The tools change nothing in your Project.
sidebar_position: 94
wrapperClassName: tutorial-page
---

# Get answers from the Kube-DC docs through your agent

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent
platform questions and get answers from the Kube-DC docs, with a link.

On your Project URL, the agent uses `search_docs` with a `query` to find
matching sections of docs.kube-dc.com. It can pass a `path` to the same
tool to read a whole page. The public documentation URL and older Project
endpoints may list `get_doc` as a separate page reader. Use the tools
advertised by your connection.

On kube-dc.cloud, the agent answered a question about pull request previews
24 seconds after the question. Nothing in the Project changed.

## Before you start

Connect Claude Code to your Project as an MCP server. See
[Connect Claude Code to your Project](../get-started/connect-claude-code.md).

## Ask the question

1. In the folder where you added the server, start Claude Code.
2. Ask the agent to answer from the docs, not from memory. Send a message like
   this one:

   ```text
   From the Kube-DC docs only, not from memory: how long does a pull request preview live, and how do I keep one longer? Answer in four short lines and give me the docs link. Don't change anything.
   ```

   ![Claude Code with the question about the lifetime of a preview](../../images/tutorials/agent-answers-from-docs-1-question.jpg)

3. Wait for the agent. It searches the docs with its tool.

   ![Claude Code calls the docs search with the query "pull request preview environment lifetime extend"](../../images/tutorials/agent-answers-from-docs-2-search.jpg)

4. Read the answer.

   ![The answer says 72 hours after the last build, removed when the PR closes, Keep at least 24 or 72 hours on the Settings tab, and spec.previews.hours](../../images/tutorials/agent-answers-from-docs-3-answer.jpg)

## Check the result

The agent gave this answer:

```text
● By default a preview lives 72 hours after
  its last build, and it is always removed
  when the pull request closes.
  To keep one preview longer, open its
  Settings tab and choose Keep at least 24
  hours from now or Keep at least 72 hours
  from now.
  To change the lifetime for every preview
  of the app, set spec.previews.hours on the
  Application.
  If a preview has already expired, push a
  new commit to the PR or click Create
  preview on the Previews tab.
  Docs: https://docs.kube-dc.com/cloud/deploy-from-github#previews
```

The answer matches the docs page. See
[Deploy from GitHub](../../deploy-from-github.md).

## Plan usage

The docs tools use nothing from your plan. They only read the documentation
and create nothing in your Project.

## Troubleshooting

The common problems are these:

- **The agent answers from memory**: say "from the Kube-DC docs only", as in
  the question. An answer from memory can describe another platform or an
  older version.
- **The answer has no link**: ask for the link. `search_docs` returns one for
  every section it finds.
- **For the whole page**, ask the agent to pass the page URL as `path` to
  `search_docs`. The tool returns the page as Markdown.

## Related tutorials

- [Get a preview address for every pull request](../apps/pr-previews.md)
- [Keep a preview alive longer from chat](agent-keep-preview-longer.md)
- [Install the Kube-DC skills](../get-started/install-kube-dc-skills.md)
- [Connect Claude Code to your Project](../get-started/connect-claude-code.md)
