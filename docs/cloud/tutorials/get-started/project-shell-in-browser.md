---
title: Open a shell for your Project in the browser
description: The Kube-DC Project console is a terminal in the browser that is signed in to your Project, with kubectl, helm, virtctl, and the kube-dc CLI installed.
sidebar_position: 149
wrapperClassName: tutorial-page
---

# Open a shell for your Project in the browser

This tutorial is for a Project member who wants a command line without
installing anything. After you read it, you can open the Project console and
run `kubectl` in it.

The Project console is a terminal in a browser tab. It is signed in to your
Project, with your permissions. `kubectl`, `helm`, `virtctl`, and the `kube-dc`
CLI are installed, and the default namespace is the namespace of your Project.
On kube-dc.cloud, the console connected in about 19 seconds.

## Open the console

1. Open the overview of your Project.
2. Under **Set up your tools** > **Command-line access**, click **Open project console**. A browser tab opens with the terminal.

   ![The Project overview with Command-line access, Get kubeconfig, and Open project console](../../images/tutorials/project-shell-in-browser-1-overview.jpg)

## Use the console

Check the namespace, the `kubectl` version, and the installed tools:

```bash
kubectl config view --minify -o jsonpath='{..namespace}'; echo
kubectl version --client | head -1
command -v kubectl helm virtctl kube-dc
```

The commands show the following:

- The namespace is `<organization>-<project>`, where `<organization>` is your Organization name and `<project>` is your Project name.
- The client version is `Client Version: v1.35.9-kube-dc.1`.
- All four tools are in `/usr/local/bin`.

![The console shows the namespace, the kubectl version, and the four tools](../../images/tutorials/project-shell-in-browser-2-shell.jpg)

## Console features

The console has these features:

- **Shortcuts**: `kgp`, `kgd`, `kgs`, `kn`, and `khelp` are set up for you.
- **Park terminal**: keeps the session. You return to it from the **Terminals** menu. When you close the tab, the session ends.
- **Files**: files do not persist between sessions. Keep your manifests in Git.

To work from your own computer, use **Get kubeconfig** instead. See
[Get your kubeconfig and run kubectl](kubeconfig-and-kubectl.md).

## Related tutorials

- [Get your kubeconfig and run kubectl](kubeconfig-and-kubectl.md)
- [Use Terraform with your kubeconfig](../apps/terraform-with-kubeconfig.md)
- [Override Helm chart values](../kubernetes-tips/helm-values-30-seconds.md)
- [Use the kubectl aliases in the Project console](../kubernetes-tips/kubectl-aliases.md)
