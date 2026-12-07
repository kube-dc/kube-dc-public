---
title: Install the Kube-DC skills
description: One command installs the 18 Kube-DC Agent Skills into a project folder. Your coding agent then answers with the steps for Kube-DC, not with generic Kubernetes advice.
sidebar_position: 49
wrapperClassName: tutorial-page
---

# Install the Kube-DC skills

This tutorial is for a developer who uses a coding agent, such as Claude Code.
After you read it, you can install the Kube-DC Agent Skills and ask the agent a
question that it answers with steps for Kube-DC.

One command puts 18 skills into your project folder. Each skill is a procedure
with templates for one job on the platform, such as a VM, a database, an app, a
route, or a secret. On kube-dc.cloud, Claude Code loaded the `create-vm` skill
and answered with five steps specific to Kube-DC.

## Before you start

You need the following:

- Node.js with `npx` on your computer.
- A coding agent that reads skills: Claude Code, Cursor, Codex, VS Code with Copilot, or Devin Desktop.

You need no account to install the skills. They are files in your folder.

## Install the skills

1. In your project folder, install the skills:

   ```bash
   npx skills add kube-dc/kube-dc-public -y
   ```

   The installer ends with `Done!`. It reminds you to review skills before use, because they run with the permissions of your agent.

2. List the installed skills:

   ```bash
   ls .claude/skills
   ```

   ![A terminal where ls .claude/skills lists the 18 Kube-DC skills, from check-quota to use-kube-dc-cli](../../images/tutorials/install-kube-dc-skills-1-skills.jpg)

The 18 skills are `check-quota`, `create-database`, `create-project`,
`create-vm`, `deploy-app`, `deploy-web-stack`, `expose-service`,
`install-kube-dc`, `manage-access`, `manage-certificates`, `manage-cluster`,
`manage-database-credentials`, `manage-kms`, `manage-networking`,
`manage-secrets`, `manage-storage`, `ssh-into-vm`, and `use-kube-dc-cli`.

## Ask a platform question

1. Start your agent in the same folder:

   ```bash
   claude
   ```

2. Ask a question about the platform:

   ```text
   How do I create an Ubuntu VM on Kube-DC? Use your skill. Answer in five short lines.
   ```

The agent loads the `create-vm` skill and answers with five steps:

```text
● Skill(create-vm)
  ⎿  Loaded skill

● 1. Pick a Ready Project (kube-dc use
     <project>) and check CPU, memory,
     storage and IP quota.
  2. Choose Ubuntu from the live OS Images
     catalog; use its digest-pinned registry
     source with pullMethod: node and its
     default user.
  3. Pick a storage class from /api/create-v
     m/{ns}/storageclasses?purpose=vm-root,
     using one of the access and volume mode
     pairs it lists.
  4. Fill in vm-template.yaml (bridge to
     {ns}/default, authorized-keys-default,
     CPU and memory requests equal to
     limits), then run kubectl apply -f
     vm.yaml.
  5. You're done when the DataVolume is
     Succeeded, the VM is Running and the
     guest agent is connected. Connect with
     browser SSH, a Floating IP (FIP) or an
     External IP (EIP) LoadBalancer.
```

![Claude Code loads the create-vm skill and answers with five Kube-DC steps](../../images/tutorials/install-kube-dc-skills-2-answer.jpg)

## Skills and the MCP server

Skills and the MCP server do different jobs. Skills give the agent knowledge:
procedures and manifests. The MCP server gives the agent access to your
Project. In this example, no MCP server was connected, so the agent explained
the steps and created nothing. With both, the agent can do the steps for you.
See [Connect Claude Code to your Project](connect-claude-code.md).

The skills use nothing from your plan. They are files on your computer.

## Troubleshooting

The following problems can occur:

- **You want the skills in every project**: install them globally with `npx skills add kube-dc/kube-dc-public -g --all`.
- **You want only some skills**: name them, for example `npx skills add kube-dc/kube-dc-public --skill create-vm --skill deploy-app`.
- **The agent does not use a skill**: run `npx skills list` to check that the agent sees the skills. For a global install, run `npx skills list -g`. Start the agent in the folder where you installed the skills.
- **You want the latest version**: run the install command again.
- **Your app has no skills folder**: this applies to ChatGPT, Claude on the web, and Le Chat. You need nothing extra, because the Kube-DC MCP server serves the same guides.

## Related tutorials

- [Connect Claude Code to your Project](connect-claude-code.md)
- [Check what is left in your pool from chat](../ai-agents/agent-whats-left-in-pool.md)
- [AI IDE integration](../../ai-ide-integration.md)
