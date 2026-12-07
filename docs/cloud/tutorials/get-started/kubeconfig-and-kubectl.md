---
title: Get your kubeconfig and run kubectl
description: Get kubectl access to a Kube-DC Project. The console gives you the commands, kube-dc login signs you in, and kubectl works with your own Project permissions.
sidebar_position: 38
wrapperClassName: tutorial-page
---

# Get your kubeconfig and run kubectl

This tutorial is for a Project member who wants to use `kubectl`. After you
read it, you can install the `kube-dc` CLI, sign in, and run `kubectl` against
your Project with your own permissions.

The `kube-dc` CLI signs you in through the login page of your Organization. It
writes one kubectl context for each Project you can access. On kube-dc.cloud,
the first `kubectl` answer came about 31 seconds after `kube-dc login`,
including the approval of the sign-in.

## Get the commands

1. Open the overview of your Project.
2. In **Command-line access**, click **Get kubeconfig**.
3. Select your operating system.
4. Optional: on a server or over SSH, select **No browser on that computer**. You then sign in with a code.

![The Set up CLI access dialog shows how to install kube-dc, sign in and select the Project, and verify with kubectl](../../images/tutorials/kubeconfig-and-kubectl-1-dialog.jpg)

The first step in the dialog downloads the CLI, checks its checksum, and
installs it in `/usr/local/bin`.

## Sign in

1. Run the login command with a device code:

   ```bash
   kube-dc login --domain kube-dc.cloud --org <organization> --device-code
   ```

   Replace `<organization>` with the name of your Organization. The command prints a URL and a code.

2. Open the URL in any browser where you can sign in.
3. Enter the code.
4. Grant access.

![The Grant Access to kube-dc page with the Yes button](../../images/tutorials/kubeconfig-and-kubectl-2-approve.jpg)

Without `--device-code`, `kube-dc login` opens your browser itself.

## Select the Project and use kubectl

Select the Project and run a `kubectl` command:

```bash
kube-dc use kube-dc.cloud/<organization>/<project>
kubectl get deploy reels-web
```

Replace `<organization>` with your Organization name and `<project>` with your
Project name.

![The CLI switches to the context of the Project, and kubectl shows reels-web with 2/2 ready](../../images/tutorials/kubeconfig-and-kubectl-3-kubectl.jpg)

## How the CLI access works

The CLI access works as follows:

- **Contexts**: the login writes one context for each Project, named `kube-dc/<domain>/<organization>/<project>`. The `kube-dc use` command switches between them.
- **Session**: `kubectl` uses `kube-dc` to keep the session signed in. Your credentials are cached in `~/.kube-dc/`.
- **Permissions**: what you can do is set by your Project role, the same as in the console.

## Related tutorials

- [Connect Claude Code to your Project](connect-claude-code.md)
- [Use the kubectl aliases in the Project console](../kubernetes-tips/kubectl-aliases.md)
- [Open a shell for your Project in the browser](project-shell-in-browser.md)
- [CLI and kubeconfig](../../cli-kubeconfig.md)
