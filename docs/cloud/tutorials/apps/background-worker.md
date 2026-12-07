---
title: Run a background worker next to your web app
description: A background worker in Kube-DC is a second Application with the type Worker. It gets no port, no address, and no health check.
sidebar_position: 74
wrapperClassName: tutorial-page
---

# Run a background worker next to your web app

This tutorial is for a Project member who runs a web app that puts work on a
queue. After you read it, you can run a worker that takes the work from the
queue, next to the web app.

You create a second Application and set `spec.run.type` to `Worker`. A worker
gets no port, no address, and no health check. It starts, connects to your
queue, and works through it. On kube-dc.cloud, both apps were Ready about a
minute after `kubectl apply`. The log of the worker showed a vote from the web
app.

## Before you start

You need the following:

- A Project.
- `kubectl` for your Project. In the console, open your Project and click
  **Open project console**.
- A web app that puts work on a queue, and a worker image that takes work from
  it.
- The queue and the store that the two images expect.

This example uses the Docker example voting app:

- **`dockersamples/examplevotingapp_vote`**: the web app. It puts each vote on
  a Redis list.
- **`dockersamples/examplevotingapp_worker`**: the worker. It moves the votes
  to PostgreSQL.

The sample looks for a Redis named `redis` and a PostgreSQL named `db`, with
the user and password `postgres`. In this example, they run as two test
Deployments with Services of those names, from `redis:7-alpine` and
`postgres:15-alpine`. For a real app, use a managed Valkey and a managed
PostgreSQL.

The web app runs as this Application:

```yaml
apiVersion: apps.kube-dc.com/v1alpha1
kind: Application
metadata:
  name: reels-vote
spec:
  source:
    image:
      reference: dockersamples/examplevotingapp_vote:latest
  run:
    type: Web
    port: 80
```

The web app is live on its address. It takes votes and puts each one on the
queue.

![The web app shows Cats vs Dogs with two buttons, processed by the container reels-vote](../../images/tutorials/background-worker-1-web-app.jpg)

## Write the worker

The worker is a second Application. The one difference is `type: Worker`, and
it has no port to set. Save it as `worker.yaml`:

```yaml
apiVersion: apps.kube-dc.com/v1alpha1
kind: Application
metadata:
  name: reels-vote-worker
spec:
  source:
    image:
      reference: dockersamples/examplevotingapp_worker
  run:
    type: Worker
```

![The Project console shows worker.yaml with the run type Worker](../../images/tutorials/background-worker-2-manifest.jpg)

## Apply the worker

1. Apply the file with this command:

   ```bash
   kubectl apply -f worker.yaml
   ```

   ![kubectl apply reports that the application reels-vote-worker is created](../../images/tutorials/background-worker-3-apply.jpg)

2. Check both Applications:

   ```bash
   kubectl get app
   ```

   Both `reels-vote` and `reels-vote-worker` are Ready.

   ![kubectl get app shows reels-vote and reels-vote-worker as Ready](../../images/tutorials/background-worker-4-ready.jpg)

## Check the worker in the console

1. In the console, open **Applications**. Only the web app has an
   **Open the app** button, because the worker has no address.

   ![The Applications list shows Open the app for reels-vote only](../../images/tutorials/background-worker-5-list.jpg)

2. Open the worker and go to **Processes**. The type is Worker, with one
   replica.

   ![The Processes tab of reels-vote-worker shows the type Worker and 1 replica](../../images/tutorials/background-worker-6-processes.jpg)

## Read the log of the worker

Vote in the web app. Then read the last line of the worker log:

```bash
kubectl logs --tail=1 deploy/reels-vote-worker
```

The worker reports the vote:

```text
Processing vote for 'a' by 'aceaa57c93f75f1'
```

![The worker log shows Processing vote for 'a'](../../images/tutorials/background-worker-7-log.jpg)

## Differences between the two types

This table shows what `type: Worker` changes, as checked on the two
Deployments:

| Setting | Web | Worker |
|---|---|---|
| Container port | The port that you set | None |
| Service and address | Yes, with HTTPS | None |
| Health check | A readiness probe on the port | None |
| **Open the app** in the console | Yes | No |

## Resource use

A worker adds one pod. Its CPU and memory come out of your pool, like any
other pod. A worker uses no public IP address and no load balancer. The
Application object itself is free.

## Troubleshooting

Use these checks when the worker does not work:

- **The worker needs a different command**: an
  Application has no field for the command. A worker runs the default command
  of its image. Build an image whose default command is the worker, or use a
  plain Deployment.
- **The worker restarts in a loop**: it cannot reach the queue or the
  database. Read `kubectl logs deploy/<worker>` and check the names and
  variables that it expects. Add variables under `spec.run.env`, or from a
  Secret with `spec.run.envFromSecrets`.
- **You set a port on a worker**: a worker serves nothing. If the process must
  answer HTTP requests, it is a web app. Use `type: Web`.
- **One worker is too slow**: set `spec.run.replicas`, if your worker is safe
  to run more than once at a time.

## Clean up

To delete the worker, run this command:

```bash
kubectl delete app reels-vote-worker
```

## Related pages

- [Add environment variables and secrets to an app](app-env-and-secrets.md)
- [Schedule a nightly job from chat](../ai-agents/agent-nightly-job.md)
- [Create a managed Valkey cache in the console](../data-services/managed-valkey-console.md)
- [App jobs and workers](../../app-jobs-and-workers.md)
