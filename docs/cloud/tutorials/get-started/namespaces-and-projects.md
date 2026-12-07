---
title: Namespaces and Projects
description: Every Kube-DC Project is a Kubernetes namespace with its own roles and private network. Four read-only kubectl commands show what you can do inside your Project and outside it.
sidebar_position: 54
wrapperClassName: tutorial-page
---

# Namespaces and Projects

This tutorial is for a Project member who uses `kubectl`. After you read it,
you know how a Project maps to a Kubernetes namespace, and you can check what
you can do inside your Project and outside it.

A Project is the working boundary for your apps, virtual machines, and
databases. Each Project is backed by one Kubernetes namespace named
`<organization>-<project>`, with its own roles and its own private network.
Your commands work inside that namespace and are refused in any other. If each
app or environment has its own Project, a mistake in one cannot touch the
others.

## Before you start

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Check your access

1. Print the namespace that your commands use:

   ```bash
   kubectl config view --minify -o jsonpath='{..namespace}'; echo
   ```

   The namespace is your Organization name, a hyphen, and your Project name.

   ![The Project console prints the current namespace](../../images/tutorials/namespaces-and-projects-1-namespace.jpg)

2. Check if you can list pods in your Project:

   ```bash
   kubectl auth can-i list pods
   ```

3. Check the same for another namespace:

   ```bash
   kubectl auth can-i list pods -n kube-system
   ```

   The answer is `no`.

   ![The Project console where can-i answers yes in the Project and no in kube-system](../../images/tutorials/namespaces-and-projects-2-can-i.jpg)

4. List the roles of the Project:

   ```bash
   kubectl get roles
   ```

   Every Project gets the same four roles.

   ![The Project console lists the roles admin, developer, project-manager, and user](../../images/tutorials/namespaces-and-projects-3-roles.jpg)

The first three commands print the namespace and the two answers:

```text
<organization>-<project>
yes
no
```

In the output, `<organization>` is your Organization name and `<project>` is
your Project name. The last command prints the four roles:

```text
NAME              CREATED AT
admin             2026-11-03T16:05:09Z
developer         2026-11-03T16:05:10Z
project-manager   2026-11-03T16:05:10Z
user              2026-11-03T16:05:11Z
```

## Resources used from your plan

A Project is free. Its workloads use the pool of your Organization. You can set
a limit for each Project under **Manage organization** > **Projects**.

## Troubleshooting

The following problems can occur:

- **`Error from server (Forbidden)` with `-n <namespace>`**: your access is per Project. Ask an Organization administrator to give you a role in the other Project.
- **Two Projects cannot reach each other**: each Project has its own private network, and traffic between Projects is blocked by default. Publish the service, or keep the parts that talk to each other in one Project.
- **A service name from another Project resolves but does not answer**: name resolution does not give network access. See [Private networking](../../private-networking.md).
- **You do not know how many Projects to create**: create one for each app or environment, for example `shop-prod` and `shop-dev`. They all share one plan and one invoice.

## Related tutorials

- [Split dev and prod into two Projects](split-dev-and-prod.md)
- [Give a teammate a role in one Project](invite-teammate-project-role.md)
- [ConfigMap and Secret compared](../kubernetes-tips/configmap-vs-secret.md)
- [Requests and limits](../kubernetes-tips/requests-vs-limits.md)
- [Kubernetes Projects](../../kubernetes-projects.md)
