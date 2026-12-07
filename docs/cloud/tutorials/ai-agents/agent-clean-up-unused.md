---
title: Clean up unused resources safely with your agent
description: Ask an AI agent connected to Kube-DC to list unused resources first, then delete the ones you choose. Every delete asks you to type the name of the resource.
sidebar_position: 112
wrapperClassName: tutorial-page
---

# Clean up unused resources safely with your agent

This tutorial is for a Project member who uses an AI agent, such as Claude
Code, with the Kube-DC MCP server. After you read it, you can let the agent
clean up unused resources without losing anything you need.

Ask the agent to list first and delete nothing. Then say which resources to
delete. Every delete through the Kube-DC MCP server asks you, not the agent, to
type the name of the resource. In this example, two deletes are confirmed, one
is declined, and the running app stays untouched.

## List the unused resources

Send a message like this one:

```text
Clean up what I'm not using, but only look at resources whose names start with reels-. First list what is unused and why, in short lines. Delete nothing yet.
```

In this example, the agent sorts the resources into three groups:

- **Unused**: `reels-old-worker` (a Deployment with 0 replicas),
  `reels-old-data` (a 1 GiB disk that no pod or VM uses), and an old version
  record of `reels-web` (a ReplicaSet kept for rollbacks).
- **Check first**: a Secret with a token that nothing in the Project reads. The
  agent warns that it comes from an external source and comes back if deleted.
- **In use, keep**: `reels-web`, with 1 of 1 replicas running.

![The list of the agent groups the resources as unused, check first, and in use](../../images/tutorials/agent-clean-up-unused-1-list.jpg)

## Delete the resources you choose

1. Send a message like this one:

   ```text
   Yes, delete those, one at a time. Keep everything in use. Reply in one line at the end.
   ```

   Each delete opens a prompt, for example: "Delete DataVolume reels-old-data in
   project `<project>`? This cannot be undone. Type reels-old-data to confirm."

   ![The confirmation prompt asks you to type reels-old-data](../../images/tutorials/agent-clean-up-unused-2-confirm.jpg)

2. To confirm a delete, type the name of the resource. In this example, you
   type the names of the old worker and the old disk.
3. To keep a resource, press Esc. In this example, you keep the old version
   record, so you can still roll back.

   ![The third confirmation prompt, declined](../../images/tutorials/agent-clean-up-unused-3-decline.jpg)

The agent reports the result: two resources deleted, one kept, the token left
alone, and `reels-web` still running.

![The agent reports two deleted, one kept, the token left alone, and reels-web still running](../../images/tutorials/agent-clean-up-unused-4-result.jpg)

## Safe cleanup practices

Follow these practices:

- **Limit the scope**: name a prefix or a Project in the request, and ask for a
  list before any delete.
- **Rely on your role**: the agent can only see and delete what your Project
  role allows.
- **Keep old ReplicaSets**: they are small, and a rollback returns to them. See
  [Roll back a bad deploy from chat](agent-rollback.md).

## Related tutorials

- [Roll back a bad deploy from chat](agent-rollback.md)
- [Agent limits and confirmations](agent-confirmations-limits.md)
- [Audit a Project with your agent](agent-project-audit.md)
