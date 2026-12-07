---
title: Use the kubectl aliases in the Project console
description: The Project console comes with 48 kubectl shortcuts. The khelp command lists the main ones, and you can copy them to your own shell.
sidebar_position: 156
wrapperClassName: tutorial-page
---

# Use the kubectl aliases in the Project console

This tutorial is for a Project member who types `kubectl` commands often.
After you read it, you can use the shortcuts of the Project console and copy
them to your own shell.

The Project console has 48 shortcuts set up. To open it, open your Project
and click **Open project console**.

## Main aliases

The `khelp` command lists the main aliases:

| Alias | Runs |
|---|---|
| `k` | `kubectl` |
| `kgp` | `kubectl get pods` |
| `kgd` | `kubectl get deployments` |
| `kgs` | `kubectl get services` |
| `kd` | `kubectl describe` |
| `kl` | `kubectl logs` |
| `klf` | `kubectl logs -f` |
| `ka` | `kubectl apply -f` |
| `kdel` | `kubectl delete` |
| `kw` | Watch pods (`kubectl get pods -w`) |

The console also has `kn` (list or switch namespace), `h` (`helm`), `v`
(`virtctl`), and `k9` (`k9s`).

![khelp and the alias definitions in the Project console](../../images/tutorials/kubectl-aliases-1-khelp.jpg)

## Use the aliases

These commands run a test pod, watch it start, list it, read its log, and
delete it:

```bash
k run reels-alias --image=busybox:1.37 -- sh -c 'echo hello from the pod; sleep 300'
kw -l run=reels-alias      # watch it start (Ctrl+C to stop)
kgp reels-alias
kl reels-alias             # hello from the pod
kdel pod reels-alias
```

![The test pod is watched, listed, its log is read, and it is deleted with the aliases](../../images/tutorials/kubectl-aliases-2-in-use.jpg)

## Copy the aliases to your machine

To see all 48 shortcuts, run `alias` in the console. Copy the ones that you
like into your `~/.bashrc` or `~/.zshrc`, for example:

```bash
alias k=kubectl kgp='kubectl get pods' kl='kubectl logs' ka='kubectl apply -f' kdel='kubectl delete'
```

## Related tutorials

- [Open a shell for your Project in the browser](../get-started/project-shell-in-browser.md)
- [Get your kubeconfig and run kubectl](../get-started/kubeconfig-and-kubectl.md)
- [Override Helm chart values](helm-values-30-seconds.md)
