---
title: Keep a preview alive longer from chat
description: Ask an AI agent connected to Kube-DC to keep a preview for more hours. The agent calls the extend_preview tool and checks that the preview still answers.
sidebar_position: 97
wrapperClassName: tutorial-page
---

# Keep a preview alive longer from chat

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can ask the agent to
keep a preview running for a number of hours that you choose.

The agent calls the `extend_preview` tool. The tool moves the removal of the
preview to that many hours from the request. On kube-dc.cloud, the agent moved
the removal of a preview to 72 hours from the request. It checked that the page
still answered with HTTP 200 and replied 26 seconds after the request.

## Before you start

You need the following:

- Claude Code connected to your Project as an MCP server. See
  [Connect Claude Code to your Project](../get-started/connect-claude-code.md).
- A preview. This is an app deployed with `previewHours` (a temporary copy), or
  an app that your CI labels with `preview.kube-dc.com/name`. This example uses
  `reels-preview-42`, deployed with `deploy_app` and `previewHours: 2`.

For previews of pull requests that Kube-DC builds itself, use the **Settings**
tab of the preview instead, with the option *"Keep at least 24 / 72 hours from now"*. See
[Get a preview address for every pull request](../apps/pr-previews.md).

## Ask the agent

1. In the folder where you added the server, start Claude Code.
2. Send a message like this one:

   ```text
   My preview reels-preview-42 will be removed in about two hours, but the client reviews it on Monday. Keep it for three more days from now, then tell me in two lines the exact time it will now be removed and that it still answers.
   ```

   ![Claude Code with the request to keep reels-preview-42 for three more days](../../images/tutorials/agent-keep-preview-longer-1-prompt.jpg)

3. Read the answer.

   ![Claude Code reports that reels-preview-42 will be removed at 2026-12-01 15:15:11 UTC, 72 hours later, and still answers with HTTP 200](../../images/tutorials/agent-keep-preview-longer-2-answer.jpg)

## Check the result

The agent gave this answer:

```text
● The preview reels-preview-42 will now be
  removed at 2026-12-01 15:15:11 UTC
  (Tuesday), 72 hours from now.
  It still answers: https://reels-preview-42-<organization>-<project>.<domain>
  returned HTTP 200 just now, though closing
  its pull request would still remove it
  sooner.
```

In the address, `<organization>` and `<project>` are your Organization and
Project names, and `<domain>` is the domain of your installation.

The Application shows the change in `spec.preview.keepUntil`. In this example,
the value changed from `2026-11-28T17:13:13Z` to `2026-12-01T15:15:11Z`.

## Plan usage

A preview keeps one pod running from your pool, with the size of the app, for
as long as you keep it. In this example, the pod requests the default: 50m CPU
and 256 MiB of memory. Extend a preview only as long as someone needs it. The
maximum for one extension is 720 hours (30 days).

## Troubleshooting

The common problems are these:

- **The agent cannot find the preview**: give the name of the app of the
  preview (its Deployment).
- **The preview is a pull request preview that Kube-DC builds**: keep it from
  its **Settings** tab, or change `previews.hours` for all previews of the app.
- **The preview is removed anyway**: when you close its pull request, the
  preview is removed, whatever the time.

## Clean up

To delete the preview, run this command:

```bash
kubectl delete app reels-preview-42
```

## Related tutorials

- [Get a preview address for every pull request](../apps/pr-previews.md)
- [Get answers from the Kube-DC docs through your agent](agent-answers-from-docs.md)
- [Connect Claude Code to your Project](../get-started/connect-claude-code.md)
