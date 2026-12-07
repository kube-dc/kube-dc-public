---
title: Read field docs with kubectl explain
description: kubectl explain prints the type and the description of any field of any resource, from your cluster. It lists the fields of a spec, shows the allowed values, and covers Kube-DC resources such as Application.
sidebar_position: 78
wrapperClassName: tutorial-page
---

# Read field docs with kubectl explain

This tutorial is for a Project member who writes Kubernetes YAML. After you
read it, you can look up any field of any resource from the terminal.

Run `kubectl explain <resource>.<field>.<field>`. The command prints the type
of the field and what it does, and for some fields the allowed values. The
answer comes from the API of your cluster, so it matches the version that you
run. It also covers Kube-DC resources. For example, it shows that the `type`
of an Application is `Web` or `Worker`.

## Prerequisites

You need `kubectl` for your Project. In the console, open your Project and
click **Open project console**.

## Ask about one field

Run this command:

```bash
kubectl explain deploy.spec.paused
```

The output shows the type of the field and its description:

```text
GROUP:      apps
KIND:       Deployment
VERSION:    v1

FIELD: paused <boolean>

DESCRIPTION:
    Indicates that the deployment is paused.
```

![kubectl explain deploy.spec.paused shows FIELD paused boolean and its description](../../images/tutorials/kubectl-explain-1-field.jpg)

## List the fields of a spec

Each field line has its type in angle brackets, so `grep '<'` keeps only
those lines. Run this command:

```bash
kubectl explain cronjob.spec | grep '<'
```

The output lists the fields of a CronJob spec:

```text
FIELD: spec <CronJobSpec>
  concurrencyPolicy     <string>
  failedJobsHistoryLimit        <integer>
  jobTemplate   <JobTemplateSpec> -required-
  schedule      <string> -required-
  startingDeadlineSeconds       <integer>
  successfulJobsHistoryLimit    <integer>
  suspend       <boolean>
  timeZone      <string>
```

![The eight fields of a CronJob spec with their types](../../images/tutorials/kubectl-explain-2-fields.jpg)

## Read the allowed values

To go deeper, add fields with dots. For a field with a fixed set of values,
the answer lists them under `ENUM`. Run this command:

```bash
kubectl explain cj.spec.concurrencyPolicy | head -9
```

The output includes the allowed values:

```text
FIELD: concurrencyPolicy <string>
ENUM:
    Allow
    Forbid
    Replace
```

![concurrencyPolicy is a string with the ENUM values Allow, Forbid, and Replace](../../images/tutorials/kubectl-explain-3-values.jpg)

## Ask about a Kube-DC resource

`app` is the short name of `Application`. Run this command:

```bash
kubectl explain app.spec.run.type
```

The output is:

```text
GROUP:      apps.kube-dc.com
KIND:       Application
VERSION:    v1alpha1

FIELD: type <string>
ENUM:
    Web
    Worker

DESCRIPTION:
    Type: Web (default) or Worker.
```

![The run type of an Application has the ENUM values Web and Worker, and Web is the default](../../images/tutorials/kubectl-explain-4-application.jpg)

To list every setting for how an application runs, run this command:

```bash
kubectl explain app.spec.run | grep '<'
```

![The seventeen fields of app.spec.run with their types](../../images/tutorials/kubectl-explain-5-run.jpg)

## Parts of the answer

The following table explains each line of the answer:

| Line | Meaning |
|---|---|
| `GROUP`, `KIND`, `VERSION` | The resource that the field belongs to. Together they give the `apiVersion` and `kind` of your YAML. |
| `FIELD: name <type>` | The field and its type: `<string>`, `<integer>`, `<boolean>`, or `<Object>`. `<[]string>` is a list. |
| `-required-` | The object is refused without this field. |
| `ENUM` | The only values that the field accepts. |
| `DESCRIPTION` | What the field does, and often its default. |

`kubectl explain` only reads the description of the API. It creates nothing
and uses nothing from your plan.

## Troubleshooting

These are the usual problems:

- **The description is too long to read**: add `| grep '<'` to see only the
  field names and types. Add `| head -9` to see the top of the answer.
- **You do not know the name of the resource**: `kubectl api-resources` lists
  every resource with its short name. `deploy`, `cj`, and `app` on this page
  are short names.
- **`error: field "x" does not exist`**: the path is wrong at that step. Run
  `kubectl explain` on the parent and read its field list.
- **A field that you read about is missing**: the answer describes the
  version that your cluster runs. A field that was added in a later version
  is not there.

## Related tutorials

- [Schedule a cron job in the console](../apps/schedule-cron-job.md)
- [Run a background worker next to your web app](../apps/background-worker.md)
- [Preview changes with kubectl diff](kubectl-diff.md)
